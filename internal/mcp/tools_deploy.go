package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/auth"
	"github.com/aetherix/aetherixcloud/internal/templates"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// buildSettings is the MCP shape of a service's BuildSpec.
// On update, only fields that are set are applied; omitted fields stay as they are.
type buildSettings struct {
	Builder           string            `json:"builder,omitempty" jsonschema:"auto (default), dockerfile, railpack, or image"`
	Context           string            `json:"context,omitempty" jsonschema:"root directory relative to the repo, e.g. apps/web"`
	Dockerfile        string            `json:"dockerfile,omitempty" jsonschema:"Dockerfile path relative to the context, e.g. Dockerfile or docker/api.Dockerfile"`
	Target            string            `json:"target,omitempty" jsonschema:"Dockerfile target stage"`
	BuildCommand      string            `json:"build_command,omitempty" jsonschema:"custom build command"`
	BuildCommandCamel string            `json:"buildCommand,omitempty" jsonschema:"alias of build_command"`
	StartCommand      string            `json:"start_command,omitempty" jsonschema:"command that runs the app"`
	StartCommandCamel string            `json:"startCommand,omitempty" jsonschema:"alias of start_command"`
	Args              map[string]string `json:"args,omitempty" jsonschema:"Docker build-args"`
	WatchPaths        []string          `json:"watch_paths,omitempty" jsonschema:"globs that trigger a rebuild"`
	WatchPathsCamel   []string          `json:"watchPaths,omitempty" jsonschema:"alias of watch_paths"`
	Platform          string            `json:"platform,omitempty" jsonschema:"target platform, e.g. linux/amd64"`
	ImageRetain       int               `json:"image_retain,omitempty" jsonschema:"local registry tags to keep for this service (0 = cluster default / leave unchanged on update)"`
	ImageRetainCamel  int               `json:"imageRetain,omitempty" jsonschema:"alias of image_retain"`
}

// normalize copies camelCase aliases into the canonical fields.
func (b *buildSettings) normalize() {
	if b == nil {
		return
	}
	if b.BuildCommand == "" {
		b.BuildCommand = b.BuildCommandCamel
	}
	if b.StartCommand == "" {
		b.StartCommand = b.StartCommandCamel
	}
	if b.WatchPaths == nil {
		b.WatchPaths = b.WatchPathsCamel
	}
	if b.ImageRetain == 0 {
		b.ImageRetain = b.ImageRetainCamel
	}
}

// commandsFromSpec lifts a start/build command the agent placed on the spec
// object itself (or under spec.build with either JSON name) into buildSettings.
func commandsFromSpec(spec map[string]any) *buildSettings {
	if len(spec) == 0 {
		return nil
	}
	var b buildSettings
	if raw, ok := spec["build"]; ok {
		buf, err := json.Marshal(raw)
		if err == nil {
			_ = json.Unmarshal(buf, &b)
		}
	}
	pick := func(dst *string, keys ...string) {
		if *dst != "" {
			return
		}
		for _, k := range keys {
			if s, ok := spec[k].(string); ok && s != "" {
				*dst = s
				return
			}
		}
	}
	pick(&b.BuildCommand, "build_command", "buildCommand")
	pick(&b.StartCommand, "start_command", "startCommand")
	b.normalize()
	if b.Builder == "" && b.Context == "" && b.Dockerfile == "" && b.Target == "" &&
		b.BuildCommand == "" && b.StartCommand == "" && b.Platform == "" &&
		len(b.Args) == 0 && len(b.WatchPaths) == 0 && b.ImageRetain == 0 {
		return nil
	}
	return &b
}

func mergeBuild(base, over *buildSettings) *buildSettings {
	if over == nil {
		return base
	}
	over.normalize()
	if base == nil {
		return over
	}
	base.normalize()
	out := *base
	if over.Builder != "" {
		out.Builder = over.Builder
	}
	if over.Context != "" {
		out.Context = over.Context
	}
	if over.Dockerfile != "" {
		out.Dockerfile = over.Dockerfile
	}
	if over.Target != "" {
		out.Target = over.Target
	}
	if over.BuildCommand != "" {
		out.BuildCommand = over.BuildCommand
	}
	if over.StartCommand != "" {
		out.StartCommand = over.StartCommand
	}
	if over.Args != nil {
		out.Args = over.Args
	}
	if over.WatchPaths != nil {
		out.WatchPaths = over.WatchPaths
	}
	if over.Platform != "" {
		out.Platform = over.Platform
	}
	if over.ImageRetain > 0 {
		out.ImageRetain = over.ImageRetain
	}
	return &out
}

func nonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// specIsBuildPatch reports a spec object that only sets build fields, so an
// empty update mask must not replace the rest of the service.
func specIsBuildPatch(spec map[string]any) bool {
	if len(spec) == 0 {
		return false
	}
	for k := range spec {
		switch k {
		case "build", "start_command", "startCommand", "build_command", "buildCommand":
		default:
			return false
		}
	}
	return true
}

func buildTouched(b *buildSettings) bool {
	if b == nil {
		return false
	}
	b.normalize()
	return b.Builder != "" || b.Context != "" || b.Dockerfile != "" || b.Target != "" ||
		b.BuildCommand != "" || b.StartCommand != "" || b.Platform != "" ||
		len(b.Args) > 0 || len(b.WatchPaths) > 0 || b.ImageRetain > 0
}

func applyBuild(dst *v1.BuildSpec, b *buildSettings) *v1.BuildSpec {
	if b == nil {
		return dst
	}
	b.normalize()
	if dst == nil {
		dst = &v1.BuildSpec{}
	}
	if b.Builder != "" {
		dst.Builder = b.Builder
	}
	if b.Context != "" {
		dst.Context = strings.Trim(b.Context, "/")
	}
	if b.Dockerfile != "" {
		dst.Dockerfile = b.Dockerfile
	}
	if b.Target != "" {
		dst.Target = b.Target
	}
	if b.BuildCommand != "" {
		dst.BuildCommand = b.BuildCommand
	}
	if b.StartCommand != "" {
		dst.StartCommand = b.StartCommand
	}
	if b.Args != nil {
		dst.Args = b.Args
	}
	if b.WatchPaths != nil {
		dst.WatchPaths = b.WatchPaths
	}
	if b.Platform != "" {
		dst.Platform = b.Platform
	}
	if b.ImageRetain > 0 {
		dst.ImageRetain = int32(b.ImageRetain)
	}
	return dst
}

func (s *Server) registerDeployTools() {
	type createServiceIn struct {
		Project           string            `json:"project" jsonschema:"project name or ID"`
		Environment       string            `json:"environment,omitempty" jsonschema:"environment name or ID; default \"default\""`
		Name              string            `json:"name" jsonschema:"service name"`
		Image             string            `json:"image,omitempty" jsonschema:"container image, e.g. nginx:1.27"`
		GithubRepo        string            `json:"github_repo,omitempty" jsonschema:"GitHub repo owner/name to build and deploy on push"`
		GithubBranch      string            `json:"github_branch,omitempty" jsonschema:"branch to track (default main)"`
		Template          string            `json:"template,omitempty" jsonschema:"one of postgres, mysql, redis, minio (instead of image/github_repo)"`
		Replicas          int               `json:"replicas,omitempty" jsonschema:"number of replicas (default 1)"`
		Port              int               `json:"port,omitempty" jsonschema:"container port to expose over HTTPS"`
		Env               map[string]string `json:"env,omitempty" jsonschema:"plain (non-secret) environment variables; use set_variables for secrets"`
		Build             *buildSettings    `json:"build,omitempty" jsonschema:"build settings for a GitHub service: dockerfile path, context, builder, watch paths, start_command"`
		StartCommand      string            `json:"start_command,omitempty" jsonschema:"command that runs the app; same as build.start_command. Also accepted as startCommand"`
		StartCommandCamel string            `json:"startCommand,omitempty" jsonschema:"alias of start_command"`
		BuildCommand      string            `json:"build_command,omitempty" jsonschema:"build step override; same as build.build_command"`
		BuildCommandCamel string            `json:"buildCommand,omitempty" jsonschema:"alias of build_command"`
		Deploy            *bool             `json:"deploy,omitempty" jsonschema:"deploy right away (default true)"`
	}
	register(s, "create_service", "Create a service from a Docker image, a GitHub repo or a template (postgres, mysql, redis, minio) and optionally deploy it. For GitHub sources, set build.dockerfile and build.context (monorepo root) at creation.",
		auth.LevelDeploy, write("Create service", false),
		func(ctx context.Context, c *call, in createServiceIn) (any, error) {
			spec := &v1.ServiceSpec{Mode: v1.ServiceMode_SERVICE_MODE_REPLICATED, Replicas: int32(max(in.Replicas, 1)), Env: in.Env}
			template := ""
			switch {
			case in.Template != "":
				if _, ok := templates.Get(in.Template); !ok {
					return nil, templates.ErrUnknown{ID: in.Template}
				}
				template = in.Template
				// Spec overrides (env, replicas) are merged server-side with the template.
				spec.Replicas = int32(max(in.Replicas, 1))
			case in.Image != "":
				spec.Source = &v1.ServiceSource{Image: in.Image}
				spec.Image = in.Image
			case in.GithubRepo != "":
				br := in.GithubBranch
				if br == "" {
					br = "main"
				}
				spec.Source = &v1.ServiceSource{Github: &v1.GitHubSource{Repo: in.GithubRepo, Branch: br}}
			default:
				return nil, errors.New("one of image, github_repo or template is required")
			}
			if in.Port > 0 && template == "" {
				spec.Ports = []*v1.ServicePort{{ContainerPort: int32(in.Port), Protocol: v1.PortProtocol_PORT_PROTOCOL_TCP, Mode: "https"}}
			}
			in.Build = mergeBuild(in.Build, &buildSettings{
				BuildCommand: nonEmpty(in.BuildCommand, in.BuildCommandCamel),
				StartCommand: nonEmpty(in.StartCommand, in.StartCommandCamel),
			})
			if in.Build != nil && (in.Build.BuildCommand != "" || in.Build.StartCommand != "" || in.Build.Dockerfile != "" || in.Build.Context != "" || in.Build.Builder != "" || in.Build.Target != "" || in.Build.Platform != "" || len(in.Build.Args) > 0 || len(in.Build.WatchPaths) > 0 || in.Build.ImageRetain > 0) {
				spec.Build = applyBuild(nil, in.Build)
			}
			doDeploy := in.Deploy == nil || *in.Deploy
			r, err := c.api.Service.CreateService(ctx, connect.NewRequest(&v1.CreateServiceRequest{
				Project: in.Project, Environment: in.Environment, Name: in.Name, Spec: spec, Deploy: doDeploy, Template: template}))
			if err != nil {
				return nil, err
			}
			out := map[string]any{"service": toAny(redactedService(r.Msg.Service))}
			if len(r.Msg.GeneratedSecrets) > 0 {
				out["generated_secret_variables"] = r.Msg.GeneratedSecrets
			}
			if r.Msg.Deployment != nil {
				out["deployment"] = toAny(redactedDeployment(r.Msg.Deployment))
			}
			return out, nil
		})

	type deployIn struct {
		ref
		CommitSHA string `json:"commit_sha,omitempty" jsonschema:"commit to build (GitHub services)"`
		Ref       string `json:"ref,omitempty" jsonschema:"git ref/branch (GitHub services)"`
	}
	register(s, "deploy_service", "Deploy the service's current spec (builds first for GitHub sources).", auth.LevelDeploy, write("Deploy service", false),
		func(ctx context.Context, c *call, in deployIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			r, err := c.api.Deploy.Deploy(ctx, connect.NewRequest(&v1.DeployRequest{ServiceId: svc.Id, CommitSha: in.CommitSHA, Ref: in.Ref}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"deployment": toAny(redactedDeployment(r.Msg.Deployment))}, nil
		})

	register(s, "redeploy", "Redeploy the current image without rebuilding (picks up changed variables).", auth.LevelDeploy, write("Redeploy", false),
		func(ctx context.Context, c *call, in ref) (any, error) {
			svc, err := c.service(ctx, in)
			if err != nil {
				return nil, err
			}
			r, err := c.api.Deploy.Deploy(ctx, connect.NewRequest(&v1.DeployRequest{ServiceId: svc.Id, Redeploy: true}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"deployment": toAny(redactedDeployment(r.Msg.Deployment))}, nil
		})

	type rollbackIn struct {
		ref
		DeploymentID string `json:"deployment_id,omitempty" jsonschema:"deployment to roll back to; default the previous one"`
	}
	register(s, "rollback", "Roll a service back to a previous deployment (redeploys its spec and image digest).", auth.LevelDeploy, write("Rollback", false),
		func(ctx context.Context, c *call, in rollbackIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			r, err := c.api.Deploy.Rollback(ctx, connect.NewRequest(&v1.RollbackRequest{ServiceId: svc.Id, DeploymentId: in.DeploymentID}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"deployment": toAny(redactedDeployment(r.Msg.Deployment))}, nil
		})

	type scaleIn struct {
		ref
		Replicas int `json:"replicas" jsonschema:"desired replica count; 0 stops the service and needs confirmation"`
		Confirmation
	}
	register(s, "scale_service", "Set the replica count of a service. Scaling to 0 is destructive and needs confirm=true.", auth.LevelDeploy, destructive("Scale service"),
		func(ctx context.Context, c *call, in scaleIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			if in.Replicas < 0 {
				return nil, errors.New("replicas must be >= 0")
			}
			if in.Replicas == 0 {
				if dry, err := c.gate("scale_service", svc.Id+"=0", in.Confirmation, func() (map[string]any, error) {
					rr, _ := c.api.Service.ListReplicas(ctx, connect.NewRequest(&v1.ListReplicasRequest{ServiceId: svc.Id}))
					n := 0
					if rr != nil {
						for _, r := range rr.Msg.Replicas {
							if r.DesiredRunning {
								n++
							}
						}
					}
					return map[string]any{"action": "scale to zero", "service": svc.Name, "replicas_to_stop": n,
						"effect": "the service stops serving traffic until it is scaled up again"}, nil
				}); err != nil || dry != nil {
					return dry, err
				}
			}
			r, err := c.api.Service.ScaleService(ctx, connect.NewRequest(&v1.ScaleServiceRequest{ServiceId: svc.Id, Replicas: int32(in.Replicas)}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"executed": true, "service": toAny(redactedService(r.Msg.Service))}, nil
		})

	type setVarsIn struct {
		Project     string            `json:"project" jsonschema:"project name or ID"`
		Environment string            `json:"environment,omitempty" jsonschema:"default \"default\""`
		Service     string            `json:"service,omitempty" jsonschema:"service name or ID; empty = shared (environment-wide) variables"`
		Variables   map[string]string `json:"variables,omitempty" jsonschema:"plain variables KEY=value"`
		Secrets     map[string]string `json:"secrets,omitempty" jsonschema:"secret variables KEY=value; stored encrypted and never shown again"`
		Redeploy    bool              `json:"redeploy,omitempty" jsonschema:"redeploy the service(s) so the change takes effect"`
	}
	register(s, "set_variables", "Create or update environment variables (plain and secret). Values are never echoed back.", auth.LevelDeploy, write("Set variables", true),
		func(ctx context.Context, c *call, in setVarsIn) (any, error) {
			if len(in.Variables)+len(in.Secrets) == 0 {
				return nil, errors.New("variables or secrets required")
			}
			envID, err := c.environmentID(ctx, in.Project, in.Environment)
			if err != nil {
				return nil, err
			}
			sid := ""
			if in.Service != "" {
				svc, err := c.service(ctx, ref{in.Service, in.Project, in.Environment})
				if err != nil {
					return nil, err
				}
				sid = svc.Id
			}
			var vars []*v1.Variable
			for k, v := range in.Variables {
				vars = append(vars, &v1.Variable{Key: k, Value: v})
			}
			for k, v := range in.Secrets {
				vars = append(vars, &v1.Variable{Key: k, Value: v, Secret: true})
			}
			sort.Slice(vars, func(i, j int) bool { return vars[i].Key < vars[j].Key })
			r, err := c.api.Project.SetVariables(ctx, connect.NewRequest(&v1.SetVariablesRequest{EnvironmentId: envID, ServiceId: sid, Variables: vars, Redeploy: in.Redeploy}))
			if err != nil {
				return nil, err
			}
			set := make([]any, 0, len(r.Msg.Variables))
			for _, v := range r.Msg.Variables {
				set = append(set, toAny(redactedVariable(v)))
			}
			return map[string]any{"set": set, "redeploy": in.Redeploy}, nil
		})

	type addDomainIn struct {
		ref
		Hostname string `json:"hostname" jsonschema:"fully qualified domain, e.g. app.example.com"`
		Port     int    `json:"port,omitempty" jsonschema:"container port (default: first HTTPS/HTTP port on the service)"`
	}
	register(s, "add_domain", "Route a custom domain to a service (TLS certificates are issued automatically).", auth.LevelDeploy, write("Add domain", true),
		func(ctx context.Context, c *call, in addDomainIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			port := int32(in.Port)
			if port <= 0 {
				for _, p := range svc.Spec.GetPorts() {
					if p.ContainerPort > 0 {
						port = p.ContainerPort
						break
					}
				}
			}
			if port <= 0 {
				return nil, errors.New("port is required (service has no ports; pass port=…)")
			}
			r, err := c.api.Service.AddDomain(ctx, connect.NewRequest(&v1.AddDomainRequest{ServiceId: svc.Id, Hostname: in.Hostname, Port: port}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"domain": toAny(r.Msg.Domain), "dns_hints": r.Msg.DnsHints}, nil
		})

	register(s, "restart_service", "Restart all replicas of a service.", auth.LevelDeploy, write("Restart service", false),
		func(ctx context.Context, c *call, in ref) (any, error) {
			svc, err := c.service(ctx, in)
			if err != nil {
				return nil, err
			}
			if _, err := c.api.Service.RestartService(ctx, connect.NewRequest(&v1.RestartServiceRequest{ServiceId: svc.Id})); err != nil {
				return nil, err
			}
			return map[string]any{"restarted": svc.Name}, nil
		})

	type stopIn struct {
		ref
		Confirmation
	}
	register(s, "stop_service", "Stop a service (scale to 0). Destructive: needs confirm=true.", auth.LevelDeploy, destructive("Stop service"),
		func(ctx context.Context, c *call, in stopIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			if dry, err := c.gate("stop_service", svc.Id, in.Confirmation, func() (map[string]any, error) {
				return map[string]any{"action": "stop (scale to 0)", "service": svc.Name, "previous_replicas": svc.Spec.GetReplicas(),
					"effect": "traffic stops; use start_service or scale_service to bring it back"}, nil
			}); err != nil || dry != nil {
				return dry, err
			}
			r, err := c.api.Service.ScaleService(ctx, connect.NewRequest(&v1.ScaleServiceRequest{ServiceId: svc.Id, Replicas: 0}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"executed": true, "service": toAny(redactedService(r.Msg.Service))}, nil
		})

	type startIn struct {
		ref
		Replicas int `json:"replicas,omitempty" jsonschema:"desired replicas (default 1, or previous spec.replicas if > 0)"`
	}
	register(s, "start_service", "Start a stopped service (scale up from 0).", auth.LevelDeploy, write("Start service", false),
		func(ctx context.Context, c *call, in startIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			n := in.Replicas
			if n <= 0 {
				n = int(svc.Spec.GetReplicas())
			}
			if n <= 0 {
				n = 1
			}
			r, err := c.api.Service.ScaleService(ctx, connect.NewRequest(&v1.ScaleServiceRequest{ServiceId: svc.Id, Replicas: int32(n)}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"service": toAny(redactedService(r.Msg.Service))}, nil
		})

	type updateServiceIn struct {
		ref
		// Spec must be map[string]any (not json.RawMessage): RawMessage is []byte and
		// jsonschema-go advertises it as an array of integers, which MCP clients reject.
		Spec              map[string]any `json:"spec,omitempty" jsonschema:"ServiceSpec fields to apply (snake_case JSON object, same shape as get_service.spec). Optional when build is set. start_command / startCommand may be top-level here or under spec.build."`
		Build             *buildSettings `json:"build,omitempty" jsonschema:"build settings to change (dockerfile, context, builder, start_command, …). Omitted fields keep their current values. Takes effect on the next build (deploy_service), not a redeploy."`
		StartCommand      string         `json:"start_command,omitempty" jsonschema:"command that runs the app; same as build.start_command. Also accepted as startCommand"`
		StartCommandCamel string         `json:"startCommand,omitempty" jsonschema:"alias of start_command"`
		BuildCommand      string         `json:"build_command,omitempty" jsonschema:"build step override; same as build.build_command"`
		BuildCommandCamel string         `json:"buildCommand,omitempty" jsonschema:"alias of build_command"`
		UpdateMask        []string       `json:"update_mask,omitempty" jsonschema:"top-level ServiceSpec field names to replace; empty replaces the whole spec. \"build\" is added automatically when build is set."`
		Redeploy          bool           `json:"redeploy,omitempty" jsonschema:"roll out the current image after updating (does not rebuild). Use deploy_service to rebuild with new build settings."`
	}
	register(s, "update_service", "Update a service's spec (ports, volumes, resources, health checks, env, build settings, placement, …). The runtime start command is spec.command (argv, update_mask [\"command\"]), shown as Start command in the dashboard. build.start_command is only the Railpack build-time start. Set build.dockerfile / build.context for how a GitHub service is built. Env secrets stay redacted on read.",
		auth.LevelDeploy, write("Update service", true),
		func(ctx context.Context, c *call, in updateServiceIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			if len(in.Spec) == 0 && in.Build == nil && in.StartCommand == "" && in.StartCommandCamel == "" && in.BuildCommand == "" && in.BuildCommandCamel == "" {
				return nil, errors.New("spec or build is required")
			}
			spec := &v1.ServiceSpec{}
			if len(in.Spec) > 0 {
				raw, err := json.Marshal(in.Spec)
				if err != nil {
					return nil, err
				}
				if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, spec); err != nil {
					return nil, err
				}
			}
			in.Build = mergeBuild(commandsFromSpec(in.Spec), in.Build)
			in.Build = mergeBuild(in.Build, &buildSettings{
				BuildCommand: nonEmpty(in.BuildCommand, in.BuildCommandCamel),
				StartCommand: nonEmpty(in.StartCommand, in.StartCommandCamel),
			})
			if in.Build != nil && buildTouched(in.Build) {
				// Always overlay onto the saved build. A partial spec.build must
				// not replace the whole BuildSpec (that dropped dockerfile/context
				// and could leave start_command unset from the caller's point of view).
				var cloned *v1.BuildSpec
				if base := svc.Spec.GetBuild(); base != nil {
					cloned = proto.Clone(base).(*v1.BuildSpec)
				}
				spec.Build = applyBuild(cloned, in.Build)
				switch {
				case len(in.Spec) == 0 || specIsBuildPatch(in.Spec):
					in.UpdateMask = []string{"build"}
				case len(in.UpdateMask) > 0 && !slices.Contains(in.UpdateMask, "build"):
					in.UpdateMask = append(in.UpdateMask, "build")
				}
			}
			r, err := c.api.Service.UpdateService(ctx, connect.NewRequest(&v1.UpdateServiceRequest{
				ServiceId: svc.Id, Spec: spec, UpdateMask: in.UpdateMask}))
			if err != nil {
				return nil, err
			}
			out := map[string]any{"service": toAny(redactedService(r.Msg.Service))}
			if in.Redeploy {
				d, err := c.api.Deploy.Deploy(ctx, connect.NewRequest(&v1.DeployRequest{ServiceId: svc.Id, Redeploy: true}))
				if err != nil {
					return nil, err
				}
				out["deployment"] = toAny(redactedDeployment(d.Msg.Deployment))
			}
			return out, nil
		})

	type removeDomainIn struct {
		DomainID string `json:"domain_id" jsonschema:"domain ID from list_domains / get_service"`
	}
	register(s, "remove_domain", "Remove a custom domain from a service.", auth.LevelDeploy, write("Remove domain", true),
		func(ctx context.Context, c *call, in removeDomainIn) (any, error) {
			if in.DomainID == "" {
				return nil, errors.New("domain_id is required")
			}
			if _, err := c.api.Service.RemoveDomain(ctx, connect.NewRequest(&v1.RemoveDomainRequest{DomainId: in.DomainID})); err != nil {
				return nil, err
			}
			return map[string]any{"removed": in.DomainID}, nil
		})

	type cancelDepIn struct {
		DeploymentID string `json:"deployment_id" jsonschema:"deployment ID to cancel"`
	}
	register(s, "cancel_deployment", "Cancel an in-progress deployment.", auth.LevelDeploy, write("Cancel deployment", true),
		func(ctx context.Context, c *call, in cancelDepIn) (any, error) {
			if in.DeploymentID == "" {
				return nil, errors.New("deployment_id is required")
			}
			if _, err := c.api.Deploy.CancelDeployment(ctx, connect.NewRequest(&v1.CancelDeploymentRequest{DeploymentId: in.DeploymentID})); err != nil {
				return nil, err
			}
			return map[string]any{"cancelled": in.DeploymentID}, nil
		})

	type createProjectIn struct {
		Name        string `json:"name" jsonschema:"project name"`
		Description string `json:"description,omitempty" jsonschema:"optional project description"`
	}
	register(s, "create_project", "Create a project (with a default environment).", auth.LevelDeploy, write("Create project", false),
		func(ctx context.Context, c *call, in createProjectIn) (any, error) {
			if in.Name == "" {
				return nil, errors.New("name is required")
			}
			r, err := c.api.Project.CreateProject(ctx, connect.NewRequest(&v1.CreateProjectRequest{Name: in.Name, Description: in.Description}))
			if err != nil {
				return nil, err
			}
			return map[string]any{"project": toAny(r.Msg.Project), "environment": toAny(r.Msg.Environment)}, nil
		})

	type updateProjectIn struct {
		Project     string  `json:"project" jsonschema:"project name or ID"`
		Name        string  `json:"name,omitempty" jsonschema:"new project name"`
		Description *string `json:"description,omitempty" jsonschema:"new description; empty string clears"`
	}
	register(s, "update_project", "Rename a project and/or update its description.", auth.LevelDeploy, write("Update project", true),
		func(ctx context.Context, c *call, in updateProjectIn) (any, error) {
			if in.Project == "" {
				return nil, errors.New("project is required")
			}
			if in.Name == "" && in.Description == nil {
				return nil, errors.New("name or description is required")
			}
			req := &v1.UpdateProjectRequest{Project: in.Project, Name: in.Name}
			if in.Description != nil {
				req.Description = in.Description
			}
			r, err := c.api.Project.UpdateProject(ctx, connect.NewRequest(req))
			if err != nil {
				return nil, err
			}
			return map[string]any{"project": toAny(r.Msg.Project)}, nil
		})

	type simulatePushIn struct {
		ref
	}
	register(s, "simulate_push", "Trigger a build+deploy as if GitHub pushed to the tracked branch (GitHub-backed services).",
		auth.LevelDeploy, write("Simulate push", false),
		func(ctx context.Context, c *call, in simulatePushIn) (any, error) {
			svc, err := c.service(ctx, in.ref)
			if err != nil {
				return nil, err
			}
			r, err := c.api.GitHub.SimulatePush(ctx, connect.NewRequest(&v1.SimulatePushRequest{ServiceId: svc.Id}))
			if err != nil {
				return nil, err
			}
			return toAny(r.Msg), nil
		})

	type composeIn struct {
		Project     string   `json:"project" jsonschema:"project name or ID"`
		Environment string   `json:"environment,omitempty" jsonschema:"default \"default\""`
		ComposeYAML string   `json:"compose_yaml" jsonschema:"contents of compose.yaml (x-ports, x-machines, ... extensions supported)"`
		Services    []string `json:"services,omitempty" jsonschema:"only deploy these compose services"`
		Prune       bool     `json:"prune,omitempty" jsonschema:"remove services that are not in the file (destructive: needs confirmation)"`
		DryRun      bool     `json:"dry_run,omitempty" jsonschema:"validate and show the plan without changing anything"`
		Confirmation
	}
	register(s, "deploy_compose", "Create/update services from a compose file and deploy them. prune=true removes services missing from the file and needs confirm=true.",
		auth.LevelDeploy, destructive("Deploy compose"),
		func(ctx context.Context, c *call, in composeIn) (any, error) {
			req := &v1.DeployComposeRequest{Project: in.Project, Environment: in.Environment, ComposeYaml: in.ComposeYAML, Services: in.Services, Prune: in.Prune, DryRun: in.DryRun}
			if in.Prune && !in.DryRun {
				if dry, err := c.gate("deploy_compose", in.Project+"/"+in.Environment, in.Confirmation, func() (map[string]any, error) {
					pr := &v1.DeployComposeRequest{Project: in.Project, Environment: in.Environment, ComposeYaml: in.ComposeYAML, Services: in.Services, Prune: true, DryRun: true}
					r, err := c.api.Deploy.DeployCompose(ctx, connect.NewRequest(pr))
					if err != nil {
						return nil, err
					}
					return map[string]any{"action": "deploy compose with prune", "services_to_remove": r.Msg.Removed, "warnings": r.Msg.Warnings}, nil
				}); err != nil || dry != nil {
					return dry, err
				}
			}
			r, err := c.api.Deploy.DeployCompose(ctx, connect.NewRequest(req))
			if err != nil {
				return nil, err
			}
			svcs := make([]any, 0, len(r.Msg.Services))
			for _, sv := range r.Msg.Services {
				svcs = append(svcs, toAny(redactedService(sv)))
			}
			deps := make([]any, 0, len(r.Msg.Deployments))
			for _, d := range r.Msg.Deployments {
				deps = append(deps, toAny(redactedDeployment(d)))
			}
			return map[string]any{"dry_run": in.DryRun, "services": svcs, "deployments": deps, "warnings": r.Msg.Warnings, "removed": r.Msg.Removed}, nil
		})
}
