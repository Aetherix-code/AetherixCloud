package build

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
)

// pruneServiceImages drops older local registry tags for this service after a
// successful build, keeping the current image and up to retain-1 others.
func (w *Worker) pruneServiceImages(ctx context.Context, svc *v1.Service, image string, log io.Writer) {
	override := 0
	if bs := svc.Spec.GetBuild(); bs != nil {
		override = int(bs.ImageRetain)
	}
	retain, err := ResolveImageRetain(ctx, w.Store, override)
	if err != nil {
		fmt.Fprintf(log, "==> local image prune skipped: %v\n", err)
		return
	}
	proj, _ := store.GetProto[v1.Project](ctx, w.Store, store.TableProjects, svc.ProjectId)
	projName := svc.ProjectId
	if proj != nil && proj.Name != "" {
		projName = proj.Name
	}
	w.pruneLocalImages(ctx, projName, svc.Name, image, retain, log)
}

// pruneLocalImages removes older tags for this service from the local Docker
// daemon / embedded registry, keeping the current image and up to retain-1
// other recent tags. Best-effort — failures are logged only.
func (w *Worker) pruneLocalImages(ctx context.Context, project, service, keepImage string, retain int, log io.Writer) {
	run := w.Pipeline.Runner
	if run == nil || retain <= 0 {
		return
	}
	repo := strings.TrimSuffix(ImageRef(project, service, "x"), ":x")
	var listed captureWriter
	listed.w = io.Discard
	if err := run.Run(ctx, Cmd{Name: "docker", Args: []string{"images", "--format", "{{.Repository}}:{{.Tag}}", repo}}, &listed); err != nil {
		fmt.Fprintf(log, "==> local image prune list skipped: %v\n", err)
		return
	}
	var tags []string
	for _, line := range strings.Split(string(listed.buf), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasSuffix(line, ":<none>") {
			continue
		}
		tags = append(tags, line)
	}
	sort.Strings(tags)
	keep := map[string]bool{keepImage: true}
	extra := retain - 1
	for i := len(tags) - 1; i >= 0 && extra > 0; i-- {
		if keep[tags[i]] {
			continue
		}
		keep[tags[i]] = true
		extra--
	}
	for _, t := range tags {
		if keep[t] {
			continue
		}
		fmt.Fprintf(log, "==> pruning local image %s\n", t)
		_ = run.Run(ctx, Cmd{Name: "docker", Args: []string{"rmi", "-f", t}}, log)
	}
}
