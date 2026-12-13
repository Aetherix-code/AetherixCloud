package sleep

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"sync"
	"time"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	HeaderService = "X-Ax-Sleep-Service"
	HeaderPort    = "X-Ax-Sleep-Port"
	HeaderToken   = "X-Ax-Sleep-Token"

	DefaultAddr = "127.0.0.1:8091"
	wakeTimeout = 60 * time.Second
)

var (
	errStopped     = errors.New("service is stopped")
	errWakeTimeout = errors.New("wake timed out")
)

// Proxy is the local HTTP gateway in front of sleep-enabled services. Caddy
// routes those services here; the proxy records activity, wakes the service
// when needed, waits for a running replica, then reverse-proxies the request
// (including WebSocket upgrades).
type Proxy struct {
	Store  store.Store
	Addr   string
	Token  string
	Logger *slog.Logger
	OnWake func()

	mu        sync.Mutex
	active    map[string]int
	lastTouch map[string]time.Time
	rr        map[string]uint64
	ready     map[string]readyEntry
	transport *http.Transport
}

func (p *Proxy) log() *slog.Logger {
	if p.Logger != nil {
		return p.Logger
	}
	return slog.Default()
}

type readyEntry struct {
	ip string
	at time.Time
}

const readyTTL = 2 * time.Second

func (p *Proxy) init() {
	if p.Addr == "" {
		p.Addr = DefaultAddr
	}
	if p.active == nil {
		p.active = map[string]int{}
		p.lastTouch = map[string]time.Time{}
		p.rr = map[string]uint64{}
		p.ready = map[string]readyEntry{}
	}
	if p.transport == nil {
		p.transport = http.DefaultTransport.(*http.Transport).Clone()
		p.transport.ResponseHeaderTimeout = 60 * time.Second
	}
}

// Run serves until ctx is cancelled.
func (p *Proxy) Run(ctx context.Context) error {
	p.init()
	srv := &http.Server{Addr: p.Addr, Handler: http.HandlerFunc(p.serve), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				p.persistActive()
			}
		}
	}()
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sh)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (p *Proxy) serve(w http.ResponseWriter, r *http.Request) {
	if p.Token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(HeaderToken)), []byte(p.Token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	serviceID := r.Header.Get(HeaderService)
	port, err := strconv.Atoi(r.Header.Get(HeaderPort))
	if serviceID == "" || err != nil || port <= 0 || port > 65535 {
		http.Error(w, "bad gateway route", http.StatusBadGateway)
		return
	}
	svc, err := store.GetService(r.Context(), p.Store, serviceID)
	if err != nil || !Enabled(svc) {
		http.Error(w, "service not available", http.StatusBadGateway)
		return
	}
	p.begin(serviceID)
	defer p.end(serviceID)
	p.touch(serviceID, false)

	ip, err := p.ensureAwake(r.Context(), svc, serviceID, port)
	if err != nil {
		switch {
		case errors.Is(err, errStopped):
			http.Error(w, "This service is stopped.", http.StatusServiceUnavailable)
		case errors.Is(err, errWakeTimeout):
			w.Header().Set("Retry-After", "5")
			http.Error(w, "The service is waking up. Retry shortly.", http.StatusServiceUnavailable)
		default:
			http.Error(w, "Service unavailable.", http.StatusServiceUnavailable)
		}
		return
	}
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort(ip, strconv.Itoa(port))}
	rp := &httputil.ReverseProxy{
		Transport:     p.transport,
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = pr.In.Host
			pr.Out.Header.Del(HeaderService)
			pr.Out.Header.Del(HeaderPort)
			pr.Out.Header.Del(HeaderToken)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			p.invalidateReady(serviceID, port)
			p.log().Warn("sleep proxy upstream failed", "service", serviceID, "err", err)
			w.Header().Set("Retry-After", "2")
			http.Error(w, "The app is starting. Retry shortly.", http.StatusServiceUnavailable)
		},
	}
	rp.ServeHTTP(w, r)
}

func (p *Proxy) begin(serviceID string) {
	p.mu.Lock()
	p.active[serviceID]++
	p.mu.Unlock()
}

func (p *Proxy) end(serviceID string) {
	p.mu.Lock()
	if p.active[serviceID] > 1 {
		p.active[serviceID]--
	} else {
		delete(p.active, serviceID)
	}
	p.mu.Unlock()
	p.touch(serviceID, true)
}

// touch persists last activity at most once per 10s (force bypasses). This is
// how the idle controller sees traffic from all ingress nodes.
func (p *Proxy) touch(serviceID string, force bool) {
	now := time.Now()
	p.mu.Lock()
	if !force && now.Sub(p.lastTouch[serviceID]) < 10*time.Second {
		p.mu.Unlock()
		return
	}
	p.lastTouch[serviceID] = now
	p.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	svc, err := store.GetService(ctx, p.Store, serviceID)
	if err != nil || Sleeping(svc) {
		return
	}
	if svc.Sleep == nil {
		svc.Sleep = &v1.SleepState{}
	}
	svc.Sleep.LastActivity = timestamppb.New(now)
	_ = store.PutService(ctx, p.Store, svc)
}

func (p *Proxy) persistActive() {
	p.mu.Lock()
	ids := make([]string, 0, len(p.active))
	for id, n := range p.active {
		if n > 0 {
			ids = append(ids, id)
		}
	}
	p.mu.Unlock()
	for _, id := range ids {
		p.touch(id, true)
	}
}

func (p *Proxy) ensureAwake(ctx context.Context, svc *v1.Service, serviceID string, port int) (string, error) {
	wasSleeping := Sleeping(svc)
	if wasSleeping {
		SetSleeping(svc, false, time.Now(), "Woken by request")
		svc.UpdatedAt = timestamppb.New(time.Now())
		if err := store.PutService(ctx, p.Store, svc); err != nil {
			return "", err
		}
		if p.OnWake != nil {
			p.OnWake()
		}
		p.log().Info("service waking", "service", svc.Name)
	}
	if ip, ok := p.readyIP(ctx, svc, port, wasSleeping); ok {
		return ip, nil
	}
	if !wasSleeping && svc.Spec.GetReplicas() == 0 {
		return "", errStopped
	}
	deadline := time.NewTimer(wakeTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", errWakeTimeout
		case <-tick.C:
			cur, err := store.GetService(ctx, p.Store, serviceID)
			if err != nil {
				continue
			}
			if ip, ok := p.readyIP(ctx, cur, port, false); ok {
				return ip, nil
			}
		}
	}
}

// readyIP returns a replica IP that is running, on an up machine, and currently
// accepting connections on the app port. Replica state alone can lead the proxy
// to a container that is still starting (or has just restarted), which surfaced
// as a transient "upstream unavailable".
func (p *Proxy) readyIP(ctx context.Context, svc *v1.Service, port int, force bool) (string, bool) {
	ips := p.upstreams(ctx, svc)
	if len(ips) == 0 {
		return "", false
	}
	key := svc.Id + ":" + strconv.Itoa(port)
	now := time.Now()
	if !force {
		p.mu.Lock()
		cached, ok := p.ready[key]
		p.mu.Unlock()
		if ok && now.Sub(cached.at) < readyTTL {
			for _, ip := range ips {
				if ip == cached.ip {
					return ip, true
				}
			}
		}
	}
	p.mu.Lock()
	start := p.rr[svc.Id]
	p.rr[svc.Id] = start + 1
	p.mu.Unlock()
	for i := range ips {
		ip := ips[(start+uint64(i))%uint64(len(ips))]
		d := net.Dialer{Timeout: 1500 * time.Millisecond}
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err == nil {
			_ = conn.Close()
			p.mu.Lock()
			p.ready[key] = readyEntry{ip: ip, at: now}
			p.mu.Unlock()
			return ip, true
		}
	}
	return "", false
}

func (p *Proxy) invalidateReady(serviceID string, port int) {
	p.mu.Lock()
	delete(p.ready, serviceID+":"+strconv.Itoa(port))
	p.mu.Unlock()
}

func (p *Proxy) upstreams(ctx context.Context, svc *v1.Service) []string {
	reps, err := store.ListReplicas(ctx, p.Store, map[string]string{"service_id": svc.Id})
	if err != nil {
		return nil
	}
	machines, _ := store.ListMachines(ctx, p.Store)
	down := map[string]bool{}
	for _, m := range machines {
		if m.State == v1.MachineState_MACHINE_STATE_DOWN {
			down[m.Id] = true
		}
	}
	var ips []string
	for _, r := range reps {
		if r.DesiredRunning && r.State == v1.ReplicaState_REPLICA_STATE_RUNNING &&
			r.ContainerIp != "" && !down[r.MachineId] &&
			(svc.ActiveDeploymentId == "" || r.DeploymentId == svc.ActiveDeploymentId) {
			ips = append(ips, r.ContainerIp)
		}
	}
	return ips
}
