package upgrade

import (
	"context"
	"strings"
	"time"

	"github.com/aetherix/aetherixcloud/internal/store"
)

const settingID = "upgrade"

// Config is the cluster-wide desired upgrade state (replicated via settings).
type Config struct {
	Channel        string    `json:"channel,omitempty"`         // stable | latest
	DesiredVersion string    `json:"desired_version,omitempty"` // e.g. v0.4.0; empty = no pending target
	DownloadBase   string    `json:"download_base,omitempty"`
	Repo           string    `json:"repo,omitempty"`        // owner/name; default Aetherix-code/AetherixCloud
	MachineIDs     []string  `json:"machine_ids,omitempty"` // empty = all
	StartedAt      time.Time `json:"started_at,omitempty"`
	StartedBy      string    `json:"started_by,omitempty"`
}

// GetConfig loads upgrade settings.
func GetConfig(ctx context.Context, st store.Store) (Config, error) {
	c, err := store.GetJSON[Config](ctx, st, store.TableSettings, settingID)
	if err != nil {
		if store.IsNotFound(err) {
			return Config{Channel: "latest"}, nil
		}
		return Config{}, err
	}
	if c.Channel == "" {
		c.Channel = "latest"
	}
	return *c, nil
}

// PutConfig saves upgrade settings.
func PutConfig(ctx context.Context, st store.Store, c Config) error {
	if c.Channel == "" {
		c.Channel = "latest"
	}
	return store.PutJSON(ctx, st, store.TableSettings, settingID, nil, c)
}

// Targets reports whether machineID should apply the desired version.
func (c Config) Targets(machineID string) bool {
	if c.DesiredVersion == "" {
		return false
	}
	if len(c.MachineIDs) == 0 {
		return true
	}
	for _, id := range c.MachineIDs {
		if id == machineID {
			return true
		}
	}
	return false
}

// MaybeComplete clears DesiredVersion once every targeted machine is on the
// target with no in-progress or failed upgrade status. Returns the (possibly
// updated) config and whether it was cleared.
func MaybeComplete(ctx context.Context, st store.Store, cfg Config) (Config, bool, error) {
	if cfg.DesiredVersion == "" {
		return cfg, false, nil
	}
	ms, err := store.ListMachines(ctx, st)
	if err != nil {
		return cfg, false, err
	}
	saw := false
	for _, m := range ms {
		if !cfg.Targets(m.Id) {
			continue
		}
		saw = true
		phase := strings.ToLower(m.UpgradeStatus)
		switch phase {
		case "downloading", "restarting", "pending_restart", "failed":
			return cfg, false, nil
		}
		if !Equal(m.AgentVersion, cfg.DesiredVersion) {
			return cfg, false, nil
		}
	}
	if !saw {
		if len(cfg.MachineIDs) == 0 {
			return cfg, false, nil
		}
		// Targeted machines disappeared — clear the stale rollout below.
	}
	cfg.DesiredVersion = ""
	cfg.MachineIDs = nil
	cfg.StartedAt = time.Time{}
	if err := PutConfig(ctx, st, cfg); err != nil {
		return cfg, false, err
	}
	return cfg, true, nil
}
