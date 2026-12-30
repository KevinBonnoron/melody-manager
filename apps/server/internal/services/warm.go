package services

import (
	"context"
	"fmt"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

// WarmTrack does ahead of time the slow part of streaming a track from its
// source: resolving its address, and cutting or converting it when it is
// served cut or converted. The stream that follows then finds both held. A
// track with its own file starts at once and is left alone. It stops with ctx.
func WarmTrack(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache, trackID, userID, transcode string) error {
	ctx = abandonable(ctx)
	track, err := app.FindRecordById("tracks", trackID)
	if err != nil {
		return err
	}
	if localFile(app, track, localRoots(app)) != "" {
		return nil
	}

	source := track.GetString("source")
	sr := reg.StreamResolver(source)
	if sr == nil {
		return nil
	}

	var meta domain.TrackMetadata
	_ = track.UnmarshalJSONField("metadata", &meta)
	var segment *[2]float64
	if meta.StartTime != nil && meta.EndTime != nil {
		segment = &[2]float64{*meta.StartTime, *meta.EndTime}
	}

	sourceURL := track.GetString("origin")
	return onceMore(ctx, sr, sourceURL, pbx.EffectiveConfig(app, userID, source), func(st *providers.Stream) error {
		return prepareSource(ctx, audio, sourceURL, st, transcode, segment)
	})
}

// prepareSource fills the cache the way fromSource reads it, without serving
// anything.
func prepareSource(ctx context.Context, audio *cache.Cache, sourceURL string, st *providers.Stream, transcode string, segment *[2]float64) error {
	if audio == nil || (segment == nil && transcode == "") {
		return nil
	}

	input := st.URL
	switch {
	case st.Kind == "file":
		input = st.Path
	case st.Download != nil:
		path, err := fetchAudio(ctx, audio, sourceURL, st.Download)
		if err != nil {
			return fmt.Errorf("download: %w", err)
		}
		input = path
	}

	if segment != nil {
		_, _, err := segmentFile(ctx, audio, sourceURL, input, segment[0], segment[1])
		return err
	}
	if sameFormat(input, transcode) {
		return nil
	}
	_, _, err := transcodeFile(ctx, audio, sourceURL, input, transcode)
	return err
}
