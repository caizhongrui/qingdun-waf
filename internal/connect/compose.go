package connect

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
)

// Keep one choice for the entire operation, including upgrade rollback.
// Only Compose commands use the standalone binary. Docker exec, inspect, etc.
// still go through the client whose local endpoint was checked.
type Compose struct {
	Docker string
	bin    string
}

func (c Compose) Command(ctx context.Context, args ...string) *exec.Cmd {
	if c.bin == c.Docker {
		args = append([]string{"compose"}, args...)
	}
	return exec.CommandContext(ctx, c.bin, args...)
}

// Desktop and distro builds can include a v prefix or a build suffix.
var composeVersion = regexp.MustCompile(`^(Docker Compose version )?v?([2-9]|[1-9][0-9]+)\.[0-9]+\.[0-9]+([-+][a-zA-Z0-9.+_-]+)?$`)

func LocalCompose(ctx context.Context) (Compose, error) {
	docker, err := LocalDocker(ctx)
	if err != nil {
		return Compose{}, err
	}
	version, err := dockerQuery(ctx, docker, "compose", "version", "--short")
	if err == nil && composeVersion.MatchString(version) {
		return Compose{Docker: docker, bin: docker}, nil
	}
	if standalone, err := exec.LookPath("docker-compose"); err == nil {
		version, err := dockerQuery(ctx, standalone, "version", "--short")
		if err == nil && composeVersion.MatchString(version) {
			return Compose{Docker: docker, bin: standalone}, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return Compose{}, err
	}
	return Compose{}, errors.New("未检测到可用的 Docker Compose v2 或更高版本。请检查 docker compose version 或 docker-compose version。")
}
