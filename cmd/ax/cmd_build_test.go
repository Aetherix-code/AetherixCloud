package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aetherix/aetherixcloud/internal/api"
	"github.com/aetherix/aetherixcloud/internal/build"
	"github.com/stretchr/testify/require"
)

func TestStreamBuild(t *testing.T) {
	srv := h2cServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, build.UploadPath, r.URL.Path)
		require.Equal(t, "svc1", r.URL.Query().Get("service"))
		require.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
		b, _ := io.ReadAll(r.Body)
		io.WriteString(w, "log line for "+string(b)+"\n")
		io.WriteString(w, "\n"+build.ResultPrefix+`{"build_id":"b1","image":"127.0.0.1:5000/p/s:t","deployment_id":"d1"}`+"\n")
	}))
	defer srv.Close()
	var out bytes.Buffer
	res, err := streamBuild(context.Background(), &Context{URL: srv.URL, Token: "tok"}, build.UploadPath,
		url.Values{"service": {"svc1"}}, strings.NewReader("payload"), "application/gzip", &out)
	require.NoError(t, err)
	require.Equal(t, "d1", res.DeploymentID)
	require.Contains(t, out.String(), "log line for payload")
	require.NotContains(t, out.String(), build.ResultPrefix)

	fail := h2cServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, build.ResultPrefix+`{"build_id":"b2","error":"boom"}`+"\n")
	}))
	defer fail.Close()
	res, err = streamBuild(context.Background(), &Context{URL: fail.URL}, build.UploadPath, url.Values{}, strings.NewReader(""), "x", io.Discard)
	require.ErrorContains(t, err, "boom")
	require.Equal(t, "b2", res.BuildID)

	trunc := h2cServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "partial\n") }))
	defer trunc.Close()
	_, err = streamBuild(context.Background(), &Context{URL: trunc.URL}, build.UploadPath, url.Values{}, strings.NewReader(""), "x", io.Discard)
	require.ErrorContains(t, err, "without a result")

	denied := h2cServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", 401) }))
	defer denied.Close()
	_, err = streamBuild(context.Background(), &Context{URL: denied.URL}, build.UploadPath, url.Values{}, strings.NewReader(""), "x", io.Discard)
	require.ErrorContains(t, err, "401")
}

func TestLocalBuildCommand(t *testing.T) {
	d := t.TempDir()
	n, a, err := localBuildCommand(d, "img:1", "")
	require.NoError(t, err)
	require.Equal(t, "railpack", n)
	require.Equal(t, []string{"build", d, "--name", "img:1"}, a)

	require.NoError(t, os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM scratch"), 0o644))
	n, a, err = localBuildCommand(d, "img:1", "")
	require.NoError(t, err)
	require.Equal(t, "docker", n)
	require.Equal(t, []string{"build", "-t", "img:1", d}, a)

	n, _, err = localBuildCommand(d, "img:1", "railpack")
	require.NoError(t, err)
	require.Equal(t, "railpack", n)
	_, _, err = localBuildCommand(t.TempDir(), "i", "dockerfile")
	require.Error(t, err)
	_, _, err = localBuildCommand(d, "i", "bogus")
	require.Error(t, err)
}

func TestTrustCommands(t *testing.T) {
	c, err := trustCommands("darwin", "/tmp/ca.crt")
	require.NoError(t, err)
	require.Equal(t, []string{"sudo", "security", "add-trusted-cert", "-d", "-r", "trustRoot", "-k", "/Library/Keychains/System.keychain", "/tmp/ca.crt"}, c[0])
	c, err = trustCommands("windows", `C:\ca.crt`)
	require.NoError(t, err)
	require.Equal(t, []string{"certutil", "-addstore", "-f", "ROOT", `C:\ca.crt`}, c[0])
	c, err = trustCommands("linux", "/tmp/ca.crt")
	require.NoError(t, err)
	require.Len(t, c, 2)
	require.Contains(t, c[1][1], "update-ca")
	_, err = trustCommands("plan9", "x")
	require.Error(t, err)
	require.Contains(t, findCAScript(), "pki/authorities/local/root.crt")
}

func TestTunnelHelpers(t *testing.T) {
	require.Equal(t, "https://quick-brown-fox.trycloudflare.com",
		extractTunnelURL("2024 INF |  https://quick-brown-fox.trycloudflare.com                      |"))
	require.Empty(t, extractTunnelURL("INF Requesting new quick Tunnel"))
	tt, err := tunnelTarget(&Context{URL: "https://127.0.0.1:8443"})
	require.NoError(t, err)
	require.Equal(t, "https://localhost:8443", tt)
	tt, _ = tunnelTarget(&Context{URL: "http://10.0.0.1"})
	require.Equal(t, "http://10.0.0.1:80", tt)
	_, err = tunnelTarget(&Context{URL: "::bad"})
	require.Error(t, err)
}

// h2cServer mirrors the mesh listener (HTTP/1.1 and cleartext HTTP/2).
func h2cServer(h http.Handler) *httptest.Server { return httptest.NewServer(api.H2CHandler(h)) }
