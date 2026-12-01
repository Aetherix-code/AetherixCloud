package build

import (
	"context"

	"github.com/aetherix/aetherixcloud/internal/store"
)

const imageSettingID = "build/images"

// ImageRetainConfig is the cluster-wide setting for how many local registry
// tags to keep per service after each successful build.
type ImageRetainConfig struct {
	// Retain is how many successful local image tags to keep per service.
	// 0 → default (DefaultImageRetain). Use a large value to effectively disable pruning.
	Retain int `json:"retain"`
}

// GetImageRetainConfig loads cluster image-retain settings.
func GetImageRetainConfig(ctx context.Context, st store.Store) (ImageRetainConfig, error) {
	c, err := store.GetJSON[ImageRetainConfig](ctx, st, store.TableSettings, imageSettingID)
	if err != nil {
		if store.IsNotFound(err) {
			return ImageRetainConfig{Retain: DefaultImageRetain}, nil
		}
		return ImageRetainConfig{}, err
	}
	if c.Retain <= 0 {
		c.Retain = DefaultImageRetain
	}
	// Ignore legacy S3 archive fields if present in older JSON (Enabled/TargetID).
	return *c, nil
}

// PutImageRetainConfig saves cluster image-retain settings.
func PutImageRetainConfig(ctx context.Context, st store.Store, c ImageRetainConfig) error {
	if c.Retain <= 0 {
		c.Retain = DefaultImageRetain
	}
	return store.PutJSON(ctx, st, store.TableSettings, imageSettingID, nil, c)
}

// DefaultImageRetain is used when retain is unset.
const DefaultImageRetain = 5

// ResolveImageRetain picks how many local tags to keep: per-service BuildSpec
// override when > 0, otherwise the cluster setting.
func ResolveImageRetain(ctx context.Context, st store.Store, retainOverride int) (retain int, err error) {
	cfg, err := GetImageRetainConfig(ctx, st)
	if err != nil {
		return 0, err
	}
	retain = cfg.Retain
	if retainOverride > 0 {
		retain = retainOverride
	}
	if retain <= 0 {
		retain = DefaultImageRetain
	}
	return retain, nil
}
