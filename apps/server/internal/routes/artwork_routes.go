package routes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/KevinBonnoron/melody-manager/api/internal/app"
	"github.com/KevinBonnoron/melody-manager/api/internal/covers"
	"github.com/KevinBonnoron/melody-manager/api/internal/services"
)

func registerArtwork(g *router.RouterGroup[*core.RequestEvent], deps *app.Deps) {
	for _, collection := range []string{"albums", "artists"} {
		g.GET("/"+collection+"/{id}/artwork", func(e *core.RequestEvent) error {
			if !isAdmin(e) {
				return e.ForbiddenError("admin only", nil)
			}
			id := e.Request.PathValue("id")
			var found []covers.Candidate
			var err error
			if collection == "albums" {
				found, err = services.AlbumArtworkCandidates(e.Request.Context(), e.App, id)
			} else {
				found, err = services.ArtistArtworkCandidates(e.Request.Context(), e.App, id)
			}
			if err != nil {
				return artworkError(e, err)
			}
			if found == nil {
				found = []covers.Candidate{}
			}
			return e.JSON(http.StatusOK, map[string]any{"candidates": found})
		})

		g.PUT("/"+collection+"/{id}/cover", func(e *core.RequestEvent) error {
			if !isAdmin(e) {
				return e.ForbiddenError("admin only", nil)
			}
			id := e.Request.PathValue("id")
			if strings.HasPrefix(e.Request.Header.Get("Content-Type"), "multipart/form-data") {
				files, err := e.FindUploadedFiles("cover")
				if err != nil || len(files) != 1 {
					return e.BadRequestError("missing cover", err)
				}
				if err := services.SetCoverFromFile(e.App, collection, id, files[0]); err != nil {
					return artworkError(e, err)
				}
			} else {
				var body struct {
					URL string `json:"url"`
				}
				if err := json.NewDecoder(e.Request.Body).Decode(&body); err != nil || strings.TrimSpace(body.URL) == "" {
					return e.BadRequestError("a cover file or a url is required", err)
				}
				if err := services.SetCoverFromURL(e.Request.Context(), e.App, collection, id, strings.TrimSpace(body.URL)); err != nil {
					return artworkError(e, err)
				}
			}
			return e.JSON(http.StatusOK, map[string]any{"success": true})
		})

		g.DELETE("/"+collection+"/{id}/cover", func(e *core.RequestEvent) error {
			if !isAdmin(e) {
				return e.ForbiddenError("admin only", nil)
			}
			if err := services.RemoveCover(e.App, collection, e.Request.PathValue("id")); err != nil {
				return artworkError(e, err)
			}
			return e.NoContent(http.StatusNoContent)
		})
	}

	g.POST("/artwork/missing", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		var body struct {
			Albums  []string `json:"albums"`
			Artists []string `json:"artists"`
		}
		if err := json.NewDecoder(e.Request.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			return e.BadRequestError("invalid body", err)
		}
		task := deps.Tasks.Create(services.ArtworkTaskType, "")
		go services.FetchMissingArtwork(context.Background(), e.App, deps.Tasks, task.ID, body.Albums, body.Artists)
		return e.JSON(http.StatusAccepted, task)
	})
}

func artworkError(e *core.RequestEvent, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return e.NotFoundError("not found", err)
	}
	return e.BadRequestError(err.Error(), err)
}
