package templates_test

import (
	"strings"
	"testing"

	"github.com/aetherix/aetherixcloud/internal/templates"
	"github.com/stretchr/testify/require"
)

func TestCatalog(t *testing.T) {
	require.Equal(t, []string{"minio", "mysql", "postgres", "redis"}, templates.Names())
	_, ok := templates.Get("nope")
	require.False(t, ok)
	pg, ok := templates.Get("Postgres")
	require.True(t, ok)
	spec := templates.Spec(pg, "db")
	require.Equal(t, "postgres:16", spec.Image)
	require.Equal(t, "db-data", spec.Volumes[0].Source)
	require.Equal(t, int64(10<<30), spec.Volumes[0].SizeBytes)
	require.Contains(t, pg.Secrets, "POSTGRES_PASSWORD")
	my, ok := templates.Get("mysql")
	require.True(t, ok)
	require.Contains(t, my.Secrets, "MYSQL_ROOT_PASSWORD")
	vars := templates.SecretVariables(my, "env1", "svc1")
	require.Len(t, vars, 1)
	require.Equal(t, "MYSQL_ROOT_PASSWORD", vars[0].Key)
	require.True(t, vars[0].Secret)
	require.NotEmpty(t, vars[0].Value)
	rd, ok := templates.Get("redis")
	require.True(t, ok)
	require.Contains(t, rd.Secrets, "REDIS_PASSWORD")
	require.Contains(t, strings.Join(rd.Command, " "), "REDIS_PASSWORD")
	require.NotEmpty(t, templates.RandomSecret())
}
