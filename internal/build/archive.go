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

// PruneResult summarizes a local unused-image prune pass.
type PruneResult struct {
	Removed []string `json:"removed,omitempty"`
	Kept    int      `json:"kept"`
	Error   string   `json:"error,omitempty"`
}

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
	_, _ = w.pruneLocalImages(ctx, projName, svc.Name, image, retain, log)
}

// PruneUnusedImages applies the cluster retain policy to every service, deletes
// orphaned local-registry tags (repos with no matching service), and removes
// dangling Docker layers. BuildKit cache repos (ax-cache/…) are left alone.
func (w *Worker) PruneUnusedImages(ctx context.Context, log io.Writer) PruneResult {
	if log == nil {
		log = io.Discard
	}
	run := w.Pipeline.Runner
	if run == nil {
		return PruneResult{Error: "no docker runner on this node"}
	}

	svcs, err := store.ListServices(ctx, w.Store, nil)
	if err != nil {
		return PruneResult{Error: err.Error()}
	}
	projects, _ := store.ListProto[v1.Project](ctx, w.Store, store.TableProjects, store.Query{})
	projName := map[string]string{}
	for _, p := range projects {
		projName[p.Id] = p.Name
	}

	known := map[string]serviceKeep{} // repo -> keep policy
	for _, svc := range svcs {
		if svc.Spec == nil {
			continue
		}
		pn := projName[svc.ProjectId]
		if pn == "" {
			pn = svc.ProjectId
		}
		repo := strings.TrimSuffix(ImageRef(pn, svc.Name, "x"), ":x")
		override := 0
		if bs := svc.Spec.GetBuild(); bs != nil {
			override = int(bs.ImageRetain)
		}
		retain, rerr := ResolveImageRetain(ctx, w.Store, override)
		if rerr != nil {
			fmt.Fprintf(log, "==> retain resolve for %s: %v\n", svc.Name, rerr)
			retain = DefaultImageRetain
		}
		known[repo] = serviceKeep{image: svc.Spec.Image, retain: retain}
	}

	var listed captureWriter
	listed.w = io.Discard
	if err := run.Run(ctx, Cmd{Name: "docker", Args: []string{"images", "--format", "{{.Repository}}:{{.Tag}}"}}, &listed); err != nil {
		return PruneResult{Error: "list images: " + err.Error()}
	}

	byRepo := map[string][]string{}
	for _, line := range strings.Split(string(listed.buf), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasSuffix(line, ":<none>") {
			continue
		}
		repo, ok := repoOfLocalImage(line)
		if !ok {
			continue
		}
		if strings.Contains(repo, "/ax-cache/") {
			continue
		}
		byRepo[repo] = append(byRepo[repo], line)
	}

	var removed []string
	kept := 0
	for repo, tags := range byRepo {
		sort.Strings(tags)
		if sk, ok := known[repo]; ok {
			gone, keepN := w.pruneTagSet(ctx, tags, sk.image, sk.retain, log)
			removed = append(removed, gone...)
			kept += keepN
			continue
		}
		for _, t := range tags {
			fmt.Fprintf(log, "==> pruning orphan image %s\n", t)
			if err := run.Run(ctx, Cmd{Name: "docker", Args: []string{"rmi", "-f", t}}, log); err == nil {
				removed = append(removed, t)
			}
		}
	}

	fmt.Fprintln(log, "==> docker image prune (dangling)")
	_ = run.Run(ctx, Cmd{Name: "docker", Args: []string{"image", "prune", "-f"}}, log)

	sort.Strings(removed)
	return PruneResult{Removed: removed, Kept: kept}
}

type serviceKeep struct {
	image  string
	retain int
}

// repoOfLocalImage returns the repository for a local-registry ref
// ("127.0.0.1:5000/proj/svc:tag" → "127.0.0.1:5000/proj/svc").
func repoOfLocalImage(ref string) (repo string, ok bool) {
	if !strings.HasPrefix(ref, LocalRegistry+"/") {
		return "", false
	}
	i := strings.LastIndex(ref, ":")
	if i <= len(LocalRegistry) {
		return "", false
	}
	return ref[:i], true
}

// pruneLocalImages removes older tags for this service from the local Docker
// daemon, keeping the current image and up to retain-1 other recent tags.
// Best-effort — failures are logged only.
func (w *Worker) pruneLocalImages(ctx context.Context, project, service, keepImage string, retain int, log io.Writer) (removed []string, kept int) {
	run := w.Pipeline.Runner
	if run == nil || retain <= 0 {
		return nil, 0
	}
	repo := strings.TrimSuffix(ImageRef(project, service, "x"), ":x")
	var listed captureWriter
	listed.w = io.Discard
	if err := run.Run(ctx, Cmd{Name: "docker", Args: []string{"images", "--format", "{{.Repository}}:{{.Tag}}", repo}}, &listed); err != nil {
		fmt.Fprintf(log, "==> local image prune list skipped: %v\n", err)
		return nil, 0
	}
	var tags []string
	for _, line := range strings.Split(string(listed.buf), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasSuffix(line, ":<none>") {
			continue
		}
		tags = append(tags, line)
	}
	return w.pruneTagSet(ctx, tags, keepImage, retain, log)
}

func (w *Worker) pruneTagSet(ctx context.Context, tags []string, keepImage string, retain int, log io.Writer) (removed []string, kept int) {
	run := w.Pipeline.Runner
	if run == nil || retain <= 0 {
		return nil, 0
	}
	sort.Strings(tags)
	keep := map[string]bool{}
	if keepImage != "" {
		keep[keepImage] = true
	}
	extra := retain - len(keep)
	if extra < 0 {
		extra = 0
	}
	for i := len(tags) - 1; i >= 0 && extra > 0; i-- {
		if keep[tags[i]] {
			continue
		}
		keep[tags[i]] = true
		extra--
	}
	for _, t := range tags {
		if keep[t] {
			kept++
			continue
		}
		fmt.Fprintf(log, "==> pruning local image %s\n", t)
		if err := run.Run(ctx, Cmd{Name: "docker", Args: []string{"rmi", "-f", t}}, log); err == nil {
			removed = append(removed, t)
		}
	}
	return removed, kept
}
