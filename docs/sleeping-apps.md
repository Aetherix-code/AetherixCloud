# Sleeping apps (scale to zero)

Sleeping apps are an **opt-in** feature for replicated HTTP services. When a
service has been idle for its configured timeout, AetherixCloud scales it to
zero; the next request wakes it automatically.

## Enabling

Service → **Settings → Sleep**:

- enable **Scale to zero when idle**;
- set the idle timeout (default 15 minutes, range 1–1440);
- optionally pause the sleep policy at any time.

The service must:

- be in replicated mode (global services cannot sleep);
- have at least one HTTPS/HTTP domain (traffic is measured at ingress);
- use an active deployment.

Manual **Sleep now** and **Wake** actions are available in Settings; deploying,
restarting, scaling, or rolling back a sleeping service wakes it.

## How wake works

Ingress routes sleep-enabled services through a local wake gateway in
`aetherixd` (loopback only, protected by a per-process token):

```
client → Caddy → local wake gateway → running replica
                       │
                       ├─ record activity
                       ├─ clear sleeping + trigger the scheduler
                       └─ wait for a healthy replica, then proxy
```

The gateway forwards HTTP, streaming responses and WebSocket upgrades. If the
first request arrives after idle, it waits up to 60 seconds for the replica to
become healthy; on failure it returns `503` with `Retry-After`.

Long-lived connections keep the service awake: the gateway heartbeats activity
while a request/WebSocket is open, so the idle controller will not sleep it.

## Behaviour while sleeping

- Replicas are stopped (containers removed) and the configured replica count is
  preserved. Logs are archived as usual and remain searchable.
- The service card and panel show **Sleeping**.
- The deployment stays active; this is not the same as manually stopping the
  service (scale 0). A stopped service does not wake on request.
- Deploying a new version wakes the service so the rollout can be health-gated.

## Limitations

- Traffic is measured through Caddy. Calls that bypass ingress (for example
  direct mesh/container calls) do not count as activity.
- Sleep is intended for stateless HTTP services. Stateful databases can sleep,
  but cold start and connection pools make it a poor fit; prefer leaving them
  always on.
- A cold request pays container start + health-check time. Keep images small and
  health checks fast.
- The wake gateway is on loopback with a per-process token; Caddy is the only
  intended caller.
