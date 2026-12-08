// Package metrics samples per-replica Docker stats into a node-local ring
// buffer and serves them at GET /api/metrics?service_id=… for the dashboard
// Metrics tab, GET /api/metrics?overview=1 for the Monitor page's fleet-wide
// current usage, and GET /api/metrics?projects=1 for project-card sparklines
// (both merged across peer nodes).
package metrics
