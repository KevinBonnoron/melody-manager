package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/KevinBonnoron/melody-manager/api/internal/app"
	"github.com/KevinBonnoron/melody-manager/api/internal/config"
	"github.com/KevinBonnoron/melody-manager/api/internal/devices"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/netaddr"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/players"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
	"github.com/KevinBonnoron/melody-manager/api/internal/services"
	"github.com/KevinBonnoron/melody-manager/api/internal/sonos"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
	"github.com/KevinBonnoron/melody-manager/api/internal/version"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

func appShellCORS() *hook.Handler[*core.RequestEvent] {
	return &hook.Handler[*core.RequestEvent]{
		Priority: apis.DefaultCorsMiddlewarePriority - 1,
		Func: func(e *core.RequestEvent) error {
			origin := e.Request.Header.Get("Origin")
			if !isAppShellOrigin(origin) {
				return e.Next()
			}

			header := e.Response.Header()
			header.Set("Access-Control-Allow-Origin", origin)
			header.Add("Vary", "Origin")
			if e.Request.Method != http.MethodOptions {
				e.Request.Header.Del("Origin")
				return e.Next()
			}

			header.Set("Access-Control-Allow-Methods", "GET,HEAD,PUT,PATCH,POST,DELETE")
			if requested := e.Request.Header.Get("Access-Control-Request-Headers"); requested != "" {
				header.Set("Access-Control-Allow-Headers", requested)
			}
			return e.NoContent(http.StatusNoContent)
		},
	}
}

func isAppShellOrigin(origin string) bool {
	scheme, _, found := strings.Cut(origin, "://")
	return found && scheme != "http" && scheme != "https"
}

func Register(se *core.ServeEvent, deps *app.Deps) {
	bindAuthSessionMiddleware(se)
	se.Router.Bind(appShellCORS())
	registerCLIPairing(se)

	se.Router.GET("/api/tracks/{id}/stream", func(e *core.RequestEvent) error {
		trackID := e.Request.PathValue("id")
		uid, errResp := streamUserID(e, trackID)
		if errResp != nil {
			return errResp
		}
		return services.StreamTrack(e.Request.Context(), e.App, deps.Registry, deps.Cache, e, trackID, e.Request.URL.Query().Get("transcode"), uid)
	})
	se.Router.GET("/api/albums/{id}/cover", func(e *core.RequestEvent) error {
		album, err := e.App.FindRecordById("albums", e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("album not found", err)
		}

		name := album.GetString("cover")
		if name == "" {
			return e.NotFoundError("this album has no cover", nil)
		}

		fsys, err := e.App.NewFilesystem()
		if err != nil {
			return e.InternalServerError("storage", err)
		}
		defer fsys.Close()

		base := album.BaseFilesPath()
		thumb := fmt.Sprintf("%s/thumbs_%s/%s_%s", base, name, coverThumbSize, name)
		if err := fsys.Serve(e.Response, e.Request, thumb, name); err == nil {
			return nil
		}
		return fsys.Serve(e.Response, e.Request, base+"/"+name, name)
	})

	se.Router.GET("/api/tracks/{id}/peaks", func(e *core.RequestEvent) error {
		uid, errResp := streamUserID(e, e.Request.PathValue("id"))
		if errResp != nil {
			return errResp
		}
		peaks, err := services.TrackPeaks(e.Request.Context(), e.App, deps.Registry, deps.Cache, e.Request.PathValue("id"), uid)
		if err != nil {
			e.App.Logger().Warn("peaks unavailable", "track", e.Request.PathValue("id"), "error", err)
			peaks = []float64{}
		}
		return e.JSON(http.StatusOK, map[string]any{"peaks": peaks})
	})
	se.Router.GET("/api/share/stream/{token}", func(e *core.RequestEvent) error {
		link, err := e.App.FindFirstRecordByFilter("share_links", "token = {:t}", dbx.Params{"t": e.Request.PathValue("token")})
		if err != nil {
			return shareGone(e, "revoked")
		}
		if expiry := link.GetDateTime("expiresAt"); !expiry.IsZero() && expiry.Time().Before(time.Now()) {
			return shareGone(e, "expired")
		}

		if e.Request.Header.Get("Range") == "" {
			link.Set("plays", link.GetInt("plays")+1)
			if err := e.App.Save(link); err != nil {
				e.App.Logger().Warn("share play not counted", "token", link.GetString("token"), "error", err)
			}
		}

		return services.StreamTrack(e.Request.Context(), e.App, deps.Registry, deps.Cache, e, link.GetString("track"), e.Request.URL.Query().Get("transcode"), "")
	})

	// Which build is running. PocketBase owns /api/health and answers it with
	// its own shape, so this is beside it rather than inside it, and it is
	// asked without a token: confirming what a deployment landed is worth more
	// than keeping the revision to ourselves.
	se.Router.GET("/api/version", func(e *core.RequestEvent) error {
		revision, builtAt := version.Build()
		return e.JSON(http.StatusOK, map[string]string{"revision": revision, "builtAt": builtAt})
	})

	se.Router.GET("/api/config", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.JSON(http.StatusOK, map[string]any{"registrationAllowed": deps.Config.Get().RegistrationAllowed})
		}

		return e.JSON(http.StatusOK, struct {
			config.Config
			Path string `json:"path"`
		}{deps.Config.Get(), deps.Config.Path()})
	})

	g := se.Router.Group("/api")
	g.Bind(apis.RequireAuth())

	registerPlayer(se, g, deps)
	registerArtwork(g, deps)
	registerOIDC(g)
	registerAskMelody(g, deps.Registry)

	g.DELETE("/sessions/current", signOutCurrentSession)
	g.DELETE("/sessions/{id}", revokeAuthSession)

	g.GET("/stream-token", func(e *core.RequestEvent) error {
		trackID := e.Request.URL.Query().Get("track")
		if trackID == "" {
			return e.BadRequestError("missing track", nil)
		}
		token, err := mintStreamToken(e.App, e.Auth.Id, trackID)
		if err != nil {
			return e.InternalServerError("stream token", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"token": token, "expiresIn": int(streamTokenTTL.Seconds())})
	})

	g.GET("/plugins", func(e *core.RequestEvent) error {
		manifests := providers.Manifests()
		out := make([]providers.Manifest, 0, len(manifests))
		for _, mf := range manifests {
			mf.Unavailable = pbx.MissingConfig(e.App, mf.ID)
			out = append(out, mf)
		}
		return e.JSON(http.StatusOK, out)
	})

	g.GET("/config/address-candidates", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}

		scheme := "http"
		if e.Request.TLS != nil {
			scheme = "https"
		}

		port := ""
		if _, p, err := net.SplitHostPort(e.Request.Host); err == nil {
			port = p
		}

		candidates := []string{}
		for _, host := range netaddr.Candidates() {
			if port != "" {
				host = net.JoinHostPort(host, port)
			}
			candidates = append(candidates, scheme+"://"+host)
		}
		return e.JSON(http.StatusOK, map[string]any{"candidates": candidates})
	})
	g.PATCH("/config", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}

		next := deps.Config.Get()
		if err := e.BindBody(&next); err != nil {
			return e.BadRequestError("invalid configuration", err)
		}
		if err := deps.Config.Save(next); err != nil {
			return e.InternalServerError("configuration not saved", err)
		}
		return e.JSON(http.StatusOK, next)
	})

	g.GET("/devices", func(e *core.RequestEvent) error {
		return e.JSON(http.StatusOK, map[string]any{"success": true, "data": deps.Devices.List(userID(e))})
	})
	g.POST("/devices/{id}/volume", func(e *core.RequestEvent) error {
		dev, ok := usableDevice(deps, e)
		if !ok {
			return e.NotFoundError("device not found", nil)
		}
		var body struct {
			Volume float64 `json:"volume"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}
		volume := rounded(body.Volume)
		if clientDevice(deps, dev) {
			if !deps.Devices.SendCommand(dev.ID, fmt.Sprintf("volume:%d", volume)) {
				return e.NotFoundError("device not found", nil)
			}
			deps.Devices.SetClientVolume(dev.ID, volume)
			return e.JSON(http.StatusOK, map[string]any{"success": true})
		}
		player, speaks := deps.Devices.PlayerFor(dev)
		if !speaks {
			return e.NotFoundError("device not found", nil)
		}
		if err := player.SetVolume(e.Request.Context(), dev.IPAddress, volume); err != nil {
			return speakerError(e, err)
		}
		deps.Devices.WatchSpeaker(dev.ID)
		return e.JSON(http.StatusOK, map[string]any{"success": true})
	})
	g.POST("/search", func(e *core.RequestEvent) error {
		var body struct {
			Query  string `json:"query"`
			Type   string `json:"type"`
			Source string `json:"source"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}
		if body.Source == "library" {
			return e.JSON(http.StatusOK, toSearchResponse(services.SearchLibrary(e.App, body.Query), nil))
		}
		typ := domain.SearchResultType(body.Type)
		if typ == "" {
			typ = domain.ResultTrack
		}
		results, provErrs, err := services.SearchProviders(e.Request.Context(), e.App, deps.Registry, body.Query, typ, userID(e), body.Source)
		if errors.Is(err, services.ErrProviderUnavailable) {
			return e.ForbiddenError("providerUnavailable", err)
		}
		if err != nil {
			return e.Error(http.StatusBadGateway, "Search failed.", err)
		}
		return e.JSON(http.StatusOK, toSearchResponse(results, provErrs))
	})

	for _, kind := range []services.ImportKind{services.KindAlbum, services.KindArtist, services.KindTrack, services.KindPlaylist} {
		g.POST("/"+string(kind)+"/add", importHandler(deps, kind))
	}

	g.POST("/tracks/preview", func(e *core.RequestEvent) error {
		var body struct {
			URL string `json:"url"`
		}
		if err := e.BindBody(&body); err != nil || body.URL == "" {
			return e.BadRequestError("missing url", err)
		}

		ctx, cancel := context.WithTimeout(e.Request.Context(), previewTimeout)
		defer cancel()
		tracks, err := services.PreviewTracks(ctx, e.App, deps.Registry, body.URL, userID(e))
		if err != nil {
			if errors.Is(err, services.ErrNoProvider) {
				return e.BadRequestError("unsupportedUrl", err)
			}
			if errors.Is(err, services.ErrProviderUnavailable) {
				return e.ForbiddenError("providerUnavailable", err)
			}
			// Why a video could not be read decides what the caller does about it, so it
			// travels, but as a word this server chose: yt-dlp's own line is whatever
			// YouTube wrote, and it goes to the log where a name for it is worked out.
			if reason := ytdlp.Reason(err); reason != "" {
				cause := ytdlp.Cause(err)
				if cause == "" {
					// The only thing that says a wording has moved on. Grep for it.
					e.App.Logger().Warn("preview failed for a reason with no name", "url", body.URL, "reason", reason)
					return e.InternalServerError("preview failed", err)
				}

				e.App.Logger().Warn("preview failed", "url", body.URL, "cause", cause, "reason", reason)
				// A link this server cannot read is the caller's to fix, wherever the
				// refusal came from: the registry above, or yt-dlp looking at it.
				if cause == "unsupportedUrl" {
					return e.BadRequestError(cause, err)
				}
				return e.InternalServerError(cause, err)
			}
			return e.InternalServerError("preview failed", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"tracks": tracks})
	})

	g.POST("/local/scan", func(e *core.RequestEvent) error {
		if e.Auth.GetString("role") != "admin" {
			return e.ForbiddenError("admin only", nil)
		}
		return e.JSON(http.StatusAccepted, services.ScanLocalTask(context.Background(), e.App, deps.Tasks))
	})

	g.POST("/library/check", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}

		task := deps.Tasks.Create("check", "")
		go func() {
			deps.Tasks.Update(task.ID, func(t *tasks.Task) { t.Status = tasks.Running; t.Progress = 10 })
			result, err := services.CheckLibrary(context.Background(), e.App)
			deps.Tasks.Update(task.ID, func(t *tasks.Task) {
				if err != nil {
					t.Status = tasks.Failed
					t.Error = err.Error()
					return
				}
				t.Status = tasks.Completed
				t.Progress = 100
				t.Count = result.Lost
			})
		}()
		return e.JSON(http.StatusAccepted, task)
	})

	g.PATCH("/users/{id}/credentials", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}

		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}

		user, err := e.App.FindRecordById("users", e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("user not found", err)
		}

		if body.Email != "" && body.Email != user.Email() {
			user.SetEmail(body.Email)
		}
		if body.Password != "" {
			if len(body.Password) < passwordMinLength {
				return e.BadRequestError(fmt.Sprintf("the password must be at least %d characters", passwordMinLength), nil)
			}
			user.SetPassword(body.Password)
		}

		if err := e.App.Save(user); err != nil {
			return e.BadRequestError(err.Error(), err)
		}
		return e.JSON(http.StatusOK, map[string]any{"success": true})
	})

	// The users collection createRule stays superuser-only so that self-signup
	// remains the only public creation path (gated by the registration switch);
	// administrators create accounts here instead.
	g.POST("/users", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}

		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Name     string `json:"name"`
			Role     string `json:"role"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}

		email := strings.TrimSpace(body.Email)
		if email == "" {
			return e.BadRequestError("an email address is required", nil)
		}
		if body.Password == "" {
			return e.BadRequestError("a password is required", nil)
		}
		if len(body.Password) < passwordMinLength {
			return e.BadRequestError(fmt.Sprintf("the password must be at least %d characters", passwordMinLength), nil)
		}
		role := body.Role
		if role != "admin" {
			role = "user"
		}

		collection, err := e.App.FindCollectionByNameOrId("users")
		if err != nil {
			return e.InternalServerError("the users collection is missing", err)
		}
		record := core.NewRecord(collection)
		record.SetEmail(email)
		record.SetPassword(body.Password)
		record.Set("name", strings.TrimSpace(body.Name))
		record.Set("role", role)
		if err := e.App.Save(record); err != nil {
			return e.BadRequestError(err.Error(), err)
		}
		return e.JSON(http.StatusCreated, map[string]any{"success": true})
	})

	g.POST("/albums/{id}/download", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		id := e.Request.PathValue("id")
		task := deps.Tasks.Create("download", albumName(e.App, id))
		go services.DownloadAlbum(context.Background(), e.App, deps.Tasks, deps.Cache, task.ID, id)
		return e.JSON(http.StatusAccepted, task)
	})

	g.PATCH("/albums", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		var body struct {
			IDs []string           `json:"ids"`
			Set services.AlbumEdit `json:"set"`
		}
		if err := e.BindBody(&body); err != nil || len(body.IDs) == 0 {
			return e.BadRequestError("give the albums to edit and what to set", err)
		}
		if err := services.EditAlbums(e.App, body.IDs, body.Set); err != nil {
			return editError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"success": true})
	})

	g.PATCH("/tracks", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		var body struct {
			IDs []string           `json:"ids"`
			Set services.TrackEdit `json:"set"`
		}
		if err := e.BindBody(&body); err != nil || len(body.IDs) == 0 {
			return e.BadRequestError("give the tracks to edit and what to set", err)
		}
		albumID, removed, err := services.EditTracks(e.Request.Context(), e.App, body.IDs, body.Set)
		if err != nil {
			return editError(e, err)
		}
		response := map[string]any{"success": true, "removedAlbumIds": removed}
		if albumID != "" {
			response["albumId"] = albumID
		}
		return e.JSON(http.StatusOK, response)
	})

	g.POST("/albums/{id}/merge", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		var body struct {
			Into string `json:"into"`
		}
		if err := e.BindBody(&body); err != nil || body.Into == "" {
			return e.BadRequestError("missing destination album", err)
		}
		if err := services.MergeAlbums(e.App, e.Request.PathValue("id"), body.Into); err != nil {
			return regroupError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"success": true})
	})

	g.PATCH("/artists/{id}", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		var body struct {
			Name *string `json:"name"`
			Bio  *string `json:"bio"`
		}
		if err := e.BindBody(&body); err != nil || (body.Name == nil && body.Bio == nil) {
			return e.BadRequestError("give a name or a bio", err)
		}
		if err := services.EditArtist(e.App, e.Request.PathValue("id"), body.Name, body.Bio); err != nil {
			return editError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"success": true})
	})

	g.POST("/artists/{id}/merge", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		var body struct {
			Into string `json:"into"`
		}
		if err := e.BindBody(&body); err != nil || body.Into == "" {
			return e.BadRequestError("missing destination artist", err)
		}
		if err := services.MergeArtists(e.App, e.Request.PathValue("id"), body.Into); err != nil {
			return editError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"success": true})
	})

	g.POST("/albums/{id}/check", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		result, err := services.CheckAlbum(e.Request.Context(), e.App, e.Request.PathValue("id"))
		if err != nil {
			return e.InternalServerError("check album", err)
		}
		return e.JSON(http.StatusOK, result)
	})

	g.POST("/albums/{id}/resync", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		id := e.Request.PathValue("id")
		task := deps.Tasks.Create("resync", albumName(e.App, id))
		go services.ResyncAlbum(context.Background(), e.App, deps.Tasks, deps.Cache, task.ID, id)
		return e.JSON(http.StatusAccepted, map[string]any{"taskId": task.ID})
	})

	g.DELETE("/playlists/{id}", func(e *core.RequestEvent) error {
		rec, errResp := ownedPlaylist(e, e.App)
		if errResp != nil {
			return errResp
		}
		if err := e.App.Delete(rec); err != nil {
			return e.InternalServerError("delete failed", err)
		}
		return e.NoContent(http.StatusNoContent)
	})

	g.PUT("/playlists/{id}/cover", func(e *core.RequestEvent) error {
		rec, errResp := ownedPlaylist(e, e.App)
		if errResp != nil {
			return errResp
		}
		files, err := e.FindUploadedFiles("cover")
		if err != nil || len(files) != 1 {
			return e.BadRequestError("missing cover", err)
		}
		rec.Set("cover", files[0])
		if err := e.App.Save(rec); err != nil {
			return e.BadRequestError("invalid cover", err)
		}
		return e.JSON(http.StatusOK, rec)
	})

	g.GET("/stats/overview", func(e *core.RequestEvent) error {
		return e.JSON(http.StatusOK, services.Overview(e.App, userID(e)))
	})
	g.GET("/encore", func(e *core.RequestEvent) error {
		uid := userID(e)
		if uid == "" {
			return e.UnauthorizedError("authentication required", nil)
		}
		year, _ := strconv.Atoi(e.Request.URL.Query().Get("year"))
		loc, err := time.LoadLocation(e.Request.URL.Query().Get("tz"))
		if err != nil {
			loc = time.UTC
		}
		encore, err := services.EncoreFor(e.App, uid, year, loc)
		if err != nil {
			return e.InternalServerError("encore failed", err)
		}
		return e.JSON(http.StatusOK, encore)
	})
	g.POST("/encore/playlist", func(e *core.RequestEvent) error {
		uid := userID(e)
		if uid == "" {
			return e.UnauthorizedError("authentication required", nil)
		}
		var body struct {
			Year        int    `json:"year"`
			TZ          string `json:"tz"`
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			return e.BadRequestError("missing name", nil)
		}
		loc, err := time.LoadLocation(body.TZ)
		if err != nil {
			loc = time.UTC
		}
		playlist, err := services.SaveEncorePlaylist(e.App, uid, body.Year, loc, name, strings.TrimSpace(body.Description))
		if errors.Is(err, services.ErrEncoreEmpty) {
			return e.BadRequestError("nothing to save", err)
		}
		if err != nil {
			return e.InternalServerError("save failed", err)
		}
		return e.JSON(http.StatusOK, playlist)
	})
	g.GET("/playlists", func(e *core.RequestEvent) error {
		uid := userID(e)
		if uid == "" {
			return e.UnauthorizedError("authentication required", nil)
		}
		likes, err := e.App.FindRecordsByFilter("playlist_ratings", "user = {:u} && value = 'like'", "", 0, 0, dbx.Params{"u": uid})
		if err != nil {
			return e.InternalServerError("playlists", err)
		}
		ids := make([]string, 0, len(likes))
		for _, l := range likes {
			ids = append(ids, l.GetString("playlist"))
		}
		out := make([]*core.Record, 0, len(ids))
		for _, id := range ids {
			// FindRecordById skips the collection's rules, so they are applied here: a like
			// left on someone else's playlist made in the app must not list it.
			if r, err := e.App.FindRecordById("playlists", id); err == nil && (r.GetString("origin") != "" || r.GetString("owner") == uid) {
				out = append(out, r)
			}
		}
		return e.JSON(http.StatusOK, out)
	})
	g.GET("/playlists/{id}", func(e *core.RequestEvent) error {
		r, err := e.App.FindRecordById("playlists", e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("playlist not found", err)
		}
		// Same as the collection's read rule: an imported playlist is everyone's, one made in the
		// app only its owner's.
		if uid := userID(e); uid == "" || (r.GetString("origin") == "" && r.GetString("owner") != uid) {
			return e.NotFoundError("playlist not found", nil)
		}
		return e.JSON(http.StatusOK, r)
	})

	g.POST("/playlists", func(e *core.RequestEvent) error {
		uid := userID(e)
		if uid == "" {
			return e.UnauthorizedError("authentication required", nil)
		}
		var body struct {
			Name        string   `json:"name"`
			Description string   `json:"description"`
			TrackIDs    []string `json:"trackIds"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			return e.BadRequestError("missing name", nil)
		}

		playlist, err := services.CreatePlaylist(e.App, uid, name, strings.TrimSpace(body.Description), body.TrackIDs)
		if err != nil {
			return e.InternalServerError("create failed", err)
		}
		return e.JSON(http.StatusCreated, playlist)
	})

	g.PUT("/playlists/{id}", func(e *core.RequestEvent) error {
		var body struct {
			Name        *string   `json:"name"`
			Description *string   `json:"description"`
			Tracks      *[]string `json:"tracks"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}
		return updatePlaylist(e, func(rec *core.Record) error {
			if body.Name != nil {
				rec.Set("name", *body.Name)
			}
			if body.Description != nil {
				rec.Set("description", *body.Description)
			}
			if body.Tracks != nil {
				rec.Set("tracks", *body.Tracks)
			}
			return nil
		})
	})

	g.POST("/playlists/{id}/tracks", func(e *core.RequestEvent) error {
		var body struct {
			TrackIDs []string `json:"trackIds"`
		}
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}
		return updatePlaylist(e, func(rec *core.Record) error {
			rec.Set("tracks", union(rec.GetStringSlice("tracks"), body.TrackIDs))
			return nil
		})
	})

	g.PUT("/playlists/{id}/tracks/{trackId}", func(e *core.RequestEvent) error {
		var body struct {
			ExpectedTracks []string `json:"expectedTracks"`
			Position       int      `json:"position"`
		}
		if err := e.BindBody(&body); err != nil || body.ExpectedTracks == nil {
			return e.BadRequestError("expected tracks and position required", err)
		}
		return updatePlaylist(e, func(rec *core.Record) error {
			tracks := rec.GetStringSlice("tracks")
			if rec.GetString("type") != "manual" || rec.GetString("origin") != "" || !slices.Equal(tracks, body.ExpectedTracks) {
				return e.Error(http.StatusConflict, "The playlist changed. Ask again before moving the track.", nil)
			}
			id := e.Request.PathValue("trackId")
			from := slices.Index(tracks, id)
			if from < 0 || body.Position < 1 || body.Position > len(tracks) {
				return e.BadRequestError("invalid track or position", nil)
			}
			rec.Set("tracks", slices.Insert(slices.Delete(tracks, from, from+1), body.Position-1, id))
			return nil
		})
	})

	g.DELETE("/playlists/{id}/tracks/{trackId}", func(e *core.RequestEvent) error {
		trackID := e.Request.PathValue("trackId")
		return updatePlaylist(e, func(rec *core.Record) error {
			rec.Set("tracks", slices.DeleteFunc(rec.GetStringSlice("tracks"), func(id string) bool { return id == trackID }))
			return nil
		})
	})

	g.POST("/events", func(e *core.RequestEvent) error {
		return streamEvents(e, deps)
	})
	g.GET("/tasks", func(e *core.RequestEvent) error {
		return e.JSON(http.StatusOK, map[string]any{"tasks": deps.Tasks.List()})
	})
	g.DELETE("/tasks/completed", func(e *core.RequestEvent) error {
		deps.Tasks.ClearCompleted()
		return e.NoContent(http.StatusNoContent)
	})
}

// previewTimeout bounds a preview: reading a video's chapters can mean asking yt-dlp for its
// comments too, which is slow, but a request the caller is waiting on cannot hang for ever.
const previewTimeout = 2 * time.Minute

// importHandler accepts a URL and runs its import as a background task, refusing
// up front when the URL's provider is not usable for this user.
func importHandler(deps *app.Deps, kind services.ImportKind) func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		var body struct {
			URL string `json:"url"`
		}
		if err := e.BindBody(&body); err != nil || body.URL == "" {
			return e.BadRequestError("missing url", err)
		}
		uid := userID(e)
		// Refuse before the task exists, so the caller hears 403 providerUnavailable
		// instead of finding a failed task later; the service checks again for the
		// state at execution time.
		if providerID := providers.DetectFromURL(body.URL); providerID != "" && !pbx.ProviderUsable(e.App, uid, providerID, "import") {
			return e.ForbiddenError("providerUnavailable", fmt.Errorf("%w: %s", services.ErrProviderUnavailable, providerID))
		}
		task := deps.Tasks.Create("import", body.URL)
		go func() {
			deps.Tasks.Update(task.ID, func(t *tasks.Task) { t.Status = tasks.Running; t.Progress = 10 })
			imported, skipped, err := services.Import(context.Background(), e.App, deps.Registry, body.URL, kind, uid)
			deps.Tasks.Update(task.ID, func(t *tasks.Task) {
				if err != nil {
					t.Status = tasks.Failed
					t.Error = err.Error()
					return
				}
				t.Status = tasks.Completed
				t.Progress = 100
				t.Count = len(imported)
				t.Skipped = skipped
			})
		}()
		return e.JSON(http.StatusAccepted, task)
	}
}

const sseKeepAlive = 25 * time.Second

// deviceGrace is how long a device that has lost its stream is given to come
// back before the playback is told it has gone. One missed keep-alive and the
// reconnection that follows it fit inside; a tab that was closed does not come
// back at all, and is out once it has passed.
const deviceGrace = 30 * time.Second

func writeKeepAlive(w io.Writer, flusher http.Flusher) {
	fmt.Fprintf(w, "event: %s\ndata: {}\n\n", eventPing)
	if flusher != nil {
		flusher.Flush()
	}
}

const (
	eventRegistered  = "registered" // this client's own device, once, on connect
	eventDevices     = "devices"    // the user's device list, whenever it changes
	eventCommand     = "command"    // a transport action aimed at one device
	eventPlayhead    = "playhead"
	eventTask        = "task"         // progress of a background job
	eventPing        = "ping"         // proof of life, on a fixed schedule
	eventAuthRevoked = "auth-revoked" // this stream's authentication is no longer valid
)

func streamEvents(e *core.RequestEvent, deps *app.Deps) error {
	owner := userID(e)
	revoked, unwatchAuth := watchAuthRevocation(e.App, e.Auth, currentSessionID(e))
	defer unwatchAuth()
	var identity struct {
		Type    string `json:"type"`
		Session string `json:"session"`
		Name    string `json:"name"`
		Volume  int    `json:"volume"`
	}
	_ = e.BindBody(&identity)

	var registered *devices.Device
	if identity.Session != "" {
		device, ok := deps.Devices.RegisterClient(owner, identity.Type, identity.Session, identity.Name, identity.Volume)
		if !ok {
			return e.BadRequestError("unregisterable device type", nil)
		}
		defer func() {
			// A device whose stream has ended is not playing any more, whatever
			// the record still says, so it leaves the set rather than being left
			// in it claiming to make sound.
			//
			// Only once the last of its streams has gone, though. A browser can
			// have two open for a moment, one replacing another or two started
			// together, and the one that ends is not the device: taking it out
			// on that would stop the sound coming out of the stream that stayed.
			//
			// And not at once. A stream that ended and one that is about to come
			// back look the same from here; what tells them apart is whether the
			// device returns, which is known only afterwards, so the answer is
			// given afterwards.
			epoch, last := deps.Devices.ReleaseClient(owner, device.ID)
			if !last {
				return
			}
			time.AfterFunc(deviceGrace, func() {
				if !deps.Devices.ForgetClient(owner, device.ID, epoch) {
					return
				}
				if _, err := deps.Player.Leave(context.Background(), owner, device.ID); err != nil {
					slog.Warn("a device that went away could not be taken out of the playback", "device", device.ID, "error", err)
				}
			})
		}()
		registered = &device
	}

	w := e.Response
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	write := func(event string, payload any) {
		b, _ := json.Marshal(payload)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		if flusher != nil {
			flusher.Flush()
		}
	}

	select {
	case <-revoked:
		write(eventAuthRevoked, struct{}{})
		return nil
	default:
	}

	if registered != nil {
		write(eventRegistered, *registered)
	}
	write(eventDevices, deps.Devices.List(owner))
	for _, t := range deps.Tasks.List() {
		write(eventTask, t)
	}

	deviceCh, commandCh, playheadCh, unsubDevices := deps.Devices.Subscribe(owner)
	defer unsubDevices()
	taskCh, unsubTasks := deps.Tasks.Subscribe()
	defer unsubTasks()
	keepAlive := time.NewTicker(sseKeepAlive)
	defer keepAlive.Stop()
	ctx := e.Request.Context()
	for {
		// Prefer revocation to queued subscription events, including when
		// cancellation and a committed token change happen together.
		select {
		case <-revoked:
			write(eventAuthRevoked, struct{}{})
			return nil
		default:
		}
		select {
		case <-revoked:
			write(eventAuthRevoked, struct{}{})
			return nil
		case <-ctx.Done():
			return nil
		case <-keepAlive.C:
			writeKeepAlive(w, flusher)
		case list, ok := <-deviceCh:
			if !ok {
				return nil
			}
			write(eventDevices, list)
		case command, ok := <-commandCh:
			if !ok {
				return nil
			}
			write(eventCommand, command)
		case playhead, ok := <-playheadCh:
			if !ok {
				return nil
			}
			write(eventPlayhead, playhead)
		case task, ok := <-taskCh:
			if !ok {
				return nil
			}
			write(eventTask, task)
		}
	}
}

func streamUserID(e *core.RequestEvent, trackID string) (string, error) {
	if e.Auth != nil {
		return e.Auth.Id, nil
	}
	raw := e.Request.URL.Query().Get("token")
	if raw == "" {
		return "", e.UnauthorizedError("authentication required", nil)
	}
	uid, err := readStreamToken(e.App, raw, trackID)
	if err != nil {
		return "", e.UnauthorizedError("invalid stream token", err)
	}
	return uid, nil
}

func albumName(app core.App, id string) string {
	if rec, err := app.FindRecordById("albums", id); err == nil {
		return rec.GetString("name")
	}
	return ""
}

func speakerError(e *core.RequestEvent, err error) error {
	if errors.Is(err, players.ErrUnsupported) {
		return e.Error(http.StatusNotImplemented, "the device does not support this", err)
	}

	var fault *sonos.Fault
	if !errors.As(err, &fault) {
		return e.Error(http.StatusBadGateway, "the device could not be reached", err)
	}

	if fault.Code == sonos.TransitionNotAvailable {
		return e.Error(http.StatusConflict, "nothing is loaded on the speaker to play", err)
	}

	return e.Error(http.StatusBadGateway, fault.Error(), err)
}

func isAdmin(e *core.RequestEvent) bool {
	return e.Auth != nil && e.Auth.GetString("role") == "admin"
}

func userID(e *core.RequestEvent) string {
	if e.Auth != nil {
		return e.Auth.Id
	}
	return ""
}

const coverThumbSize = "500x500"

const passwordMinLength = 8

func rounded(v float64) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return int(math.Round(v))
}

func clientDevice(deps *app.Deps, d devices.Device) bool { return !deps.Devices.Speaks(d.Type) }

func usableDevice(deps *app.Deps, e *core.RequestEvent) (devices.Device, bool) {
	dev, ok := deps.Devices.Get(e.Request.PathValue("id"))
	if !ok || (!clientDevice(deps, dev) && !dev.Usable) {
		return devices.Device{}, false
	}
	return dev, true
}

// regroupError answers a failed move or merge: a file already sitting where a track would go is
// the caller's to settle, anything else is the server's.
func regroupError(e *core.RequestEvent, err error) error {
	if errors.Is(err, services.ErrNameTaken) {
		return e.BadRequestError(err.Error(), err)
	}
	if errors.Is(err, services.ErrEditBusy) {
		return e.Error(http.StatusServiceUnavailable, err.Error(), err)
	}
	return e.InternalServerError("regroup failed", err)
}

func editError(e *core.RequestEvent, err error) error {
	var conflict *services.ConflictError
	switch {
	case errors.As(err, &conflict):
		return e.JSON(http.StatusConflict, map[string]any{"message": conflict.Message, "code": conflict.Code, "conflictId": conflict.ID})
	case errors.Is(err, services.ErrInvalidEdit), errors.Is(err, services.ErrNameTaken):
		return e.BadRequestError(err.Error(), err)
	case errors.Is(err, services.ErrEditBusy):
		return e.Error(http.StatusServiceUnavailable, err.Error(), err)
	case errors.Is(err, services.ErrNotFound):
		return e.NotFoundError(err.Error(), err)
	}
	return e.InternalServerError("edit failed", err)
}

func updatePlaylist(e *core.RequestEvent, change func(*core.Record) error) error {
	var playlist *core.Record
	err := e.App.RunInTransaction(func(tx core.App) error {
		rec, err := ownedPlaylist(e, tx)
		if err != nil {
			return err
		}
		if err := change(rec); err != nil {
			return err
		}
		playlist = rec
		return tx.Save(rec)
	})
	if err != nil {
		if apiErr, ok := errors.AsType[*router.ApiError](err); ok {
			return apiErr
		}
		return e.InternalServerError("update failed", err)
	}
	return e.JSON(http.StatusOK, playlist)
}

func ownedPlaylist(e *core.RequestEvent, db core.App) (*core.Record, error) {
	uid := userID(e)
	if uid == "" {
		return nil, e.UnauthorizedError("authentication required", nil)
	}
	id := e.Request.PathValue("id")
	rec, err := db.FindRecordById("playlists", id)
	if err != nil {
		return nil, e.NotFoundError("playlist not found", err)
	}
	if rec.GetString("owner") != uid {
		// Someone else's playlist made in the app is not readable either, so it answers as
		// missing rather than revealing that it exists. An imported one is readable by
		// everyone, only not changeable.
		if rec.GetString("origin") == "" {
			return nil, e.NotFoundError("playlist not found", nil)
		}
		return nil, e.ForbiddenError("not your playlist", nil)
	}
	return rec, nil
}

func union(a, b []string) []string {
	seen := make(map[string]bool, len(a))
	out := make([]string, 0, len(a)+len(b))
	for _, v := range append(append([]string{}, a...), b...) {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func toSearchResponse(results []domain.SearchResult, provErrs []services.ProviderError) map[string]any {
	if provErrs == nil {
		provErrs = []services.ProviderError{}
	}
	return map[string]any{"results": services.SearchResults(results), "providerErrors": provErrs}
}
