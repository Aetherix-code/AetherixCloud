// Package sleep implements opt-in scale-to-zero for HTTP services.
package sleep

import (
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	DefaultIdleMinutes = 15
	MinIdleMinutes     = 1
	MaxIdleMinutes     = 24 * 60
)

// Policy returns the effective sleep policy, or nil when disabled/unset.
func Policy(svc *v1.Service) *v1.SleepPolicy {
	if svc == nil || svc.Spec == nil || svc.Spec.Sleep == nil || !svc.Spec.Sleep.Enabled {
		return nil
	}
	return svc.Spec.Sleep
}

// Enabled reports whether the service has opted into sleeping.
func Enabled(svc *v1.Service) bool { return Policy(svc) != nil }

// Idle returns the configured idle duration, clamped to sane bounds.
func Idle(svc *v1.Service) time.Duration {
	p := Policy(svc)
	if p == nil {
		return DefaultIdleMinutes * time.Minute
	}
	m := p.IdleMinutes
	if m <= 0 {
		m = DefaultIdleMinutes
	}
	if m < MinIdleMinutes {
		m = MinIdleMinutes
	}
	if m > MaxIdleMinutes {
		m = MaxIdleMinutes
	}
	return time.Duration(m) * time.Minute
}

// Sleeping reports whether the service is currently scaled to zero by sleep.
func Sleeping(svc *v1.Service) bool {
	return svc != nil && svc.Sleep != nil && svc.Sleep.Sleeping
}

// EffectiveReplicas returns 0 while sleeping, otherwise the configured count.
func EffectiveReplicas(svc *v1.Service, configured int32) int32 {
	if Sleeping(svc) {
		return 0
	}
	return configured
}

// State returns the mutable runtime state, creating it if needed.
func State(svc *v1.Service) *v1.SleepState {
	if svc.Sleep == nil {
		svc.Sleep = &v1.SleepState{}
	}
	return svc.Sleep
}

// Touch records activity at now.
func Touch(svc *v1.Service, now time.Time) {
	st := State(svc)
	st.LastActivity = timestamppb.New(now)
}

// SetSleeping flips the runtime state and records the transition time.
func SetSleeping(svc *v1.Service, sleeping bool, now time.Time, message string) {
	st := State(svc)
	st.Sleeping = sleeping
	st.Message = message
	if sleeping {
		st.SleptAt = timestamppb.New(now)
	} else {
		st.SleptAt = nil
		st.LastActivity = timestamppb.New(now)
	}
}
