package pbx

import (
	"math"
	"sync"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
)

const providerCacheKey = "melody.pbx.providerCache"

type snapshot[T any] struct {
	mu     sync.Mutex
	loaded bool
	value  T
	load   func(core.App) (T, error)
}

func (s *snapshot[T]) get(app core.App) (T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.loaded {
		return s.value, nil
	}
	value, err := s.load(app)
	if err != nil {
		var zero T
		return zero, err
	}
	s.value, s.loaded = value, true
	return value, nil
}

func (s *snapshot[T]) invalidate() {
	s.mu.Lock()
	s.loaded = false
	var zero T
	s.value = zero
	s.mu.Unlock()
}

type providerCache struct {
	configs *snapshot[map[string]map[string]any]
	enabled *snapshot[map[string]bool]
}

func providerCacheFor(app core.App) *providerCache {
	return app.Store().GetOrSet(providerCacheKey, func() any {
		c := &providerCache{
			configs: &snapshot[map[string]map[string]any]{load: loadConfigs},
			enabled: &snapshot[map[string]bool]{load: loadEnabled},
		}
		bindInvalidation(app, "provider_config", c.configs.invalidate)
		bindInvalidation(app, "provider_settings", c.enabled.invalidate)
		return c
	}).(*providerCache)
}

func bindInvalidation(app core.App, collection string, invalidate func()) {
	handler := &hook.Handler[*core.RecordEvent]{
		Priority: math.MinInt,
		Func: func(e *core.RecordEvent) error {
			invalidate()
			return e.Next()
		},
	}
	app.OnRecordAfterCreateSuccess(collection).Bind(handler)
	app.OnRecordAfterUpdateSuccess(collection).Bind(handler)
	app.OnRecordAfterDeleteSuccess(collection).Bind(handler)
}

func loadConfigs(app core.App) (map[string]map[string]any, error) {
	records, err := app.FindAllRecords("provider_config")
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]any, len(records))
	for _, rec := range records {
		out[rec.GetString("type")] = recordConfig(rec)
	}
	return out, nil
}

func loadEnabled(app core.App) (map[string]bool, error) {
	records, err := app.FindAllRecords("provider_settings")
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(records))
	for _, rec := range records {
		out[rec.GetString("type")] = rec.GetBool("enabled")
	}
	return out, nil
}

func ServerConfig(app core.App, providerType string) map[string]any {
	cfg, _ := ReadServerConfig(app, providerType)
	return cfg
}

func ReadServerConfig(app core.App, providerType string) (map[string]any, error) {
	var configs map[string]map[string]any
	var err error
	if app.IsTransactional() {
		configs, err = loadConfigs(app)
	} else {
		configs, err = providerCacheFor(app).configs.get(app)
	}

	stored := configs[providerType]
	out := make(map[string]any, len(stored))
	for k, v := range stored {
		out[k] = cloneValue(v)
	}
	return out, err
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = cloneValue(item)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return v
	}
}
