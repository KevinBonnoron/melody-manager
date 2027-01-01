package services

import (
	"context"
	"fmt"
	"strconv"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

// WarmTrack does ahead of time the slow part of streaming a track from its
// source: resolving its address, and cutting or converting it when it is
// served cut or converted. The stream that follows then finds both held. A
// track with its own file starts at once and is left alone, unless its level
// is evened out, which is a conversion as well. It stops with ctx.
func WarmTrack(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache, trackID, userID, transcode string) error {
	ctx = abandonable(ctx)
	track, err := app.FindRecordById("tracks", trackID)
	if err != nil {
		return err
	}
	norm := warmNormalization(app, track, userID, transcode)
	sourceURL := track.GetString("origin")
	if input := localFile(app, track, localRoots(app)); input != "" {
		if audio == nil || norm == nil {
			return nil
		}
		_, _, err := transcodeFile(ctx, audio, sourceURL, input, transcode, norm)
		return err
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

	return onceMore(ctx, sr, sourceURL, pbx.EffectiveConfig(app, userID, source), func(st *providers.Stream) error {
		return prepareSource(ctx, audio, sourceURL, st, transcode, segment, norm)
	})
}

// warmNormalization is the level a speaker is sent the track at. A browser
// evens the level out itself, and is never sent a conversion for it.
func warmNormalization(app core.App, track *core.Record, userID, transcode string) *normalization {
	if transcode == "" {
		return nil
	}
	target, wanted := NormalizationTarget(app, userID)
	if !wanted {
		return nil
	}
	return streamNormalization(app, track, strconv.FormatFloat(target, 'f', -1, 64))
}

// prepareSource fills the cache the way fromSource reads it, without serving
// anything.
func prepareSource(ctx context.Context, audio *cache.Cache, sourceURL string, st *providers.Stream, transcode string, segment *[2]float64, norm *normalization) error {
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
		path, _, err := segmentFile(ctx, audio, sourceURL, input, segment[0], segment[1])
		if err != nil || norm == nil {
			return err
		}
		sourceURL, input = segmentKey(sourceURL, segment[0], segment[1]), path
	}
	if norm == nil && sameFormat(input, transcode) {
		return nil
	}
	_, _, err := transcodeFile(ctx, audio, sourceURL, input, transcode, norm)
	return err
}
