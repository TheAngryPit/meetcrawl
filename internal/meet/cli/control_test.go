package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/meet/cli"
	mconfig "github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/openclaw/crawlkit/control"
)

func TestMetadataJSONControlSchema(t *testing.T) {
	manifest := mustManifest(t)
	if err := validateManifestExported(manifest); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(manifest.Paths.DefaultConfig, "~/") {
		t.Fatalf("default_config = %q, want ~/… portable path", manifest.Paths.DefaultConfig)
	}
}

func TestMetadataCommandMatchesManifest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, "")
	}

	expected := mustManifest(t)
	out := runMetadataApp(t)
	var got control.Manifest
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("parse metadata json: %v\n%s", err, out)
	}
	if err := validateManifestExported(got); err != nil {
		t.Fatal(err)
	}
	if !manifestsEqual(expected, got) {
		t.Fatalf("metadata mismatch:\nwant %#v\ngot  %#v", expected, got)
	}
}

func TestShippedCrawlbarManifestMatchesCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GOTELEMETRY", "off")
	t.Setenv("GOENV", filepath.Join(home, "go-env"))
	t.Setenv("GOCACHE", filepath.Join(home, "go-cache"))
	t.Setenv("GOMODCACHE", filepath.Join(home, "go-modcache"))
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, "")
	}

	root := moduleRoot(t)
	shippedPath := filepath.Join(root, "contrib", "crawlbar", "meetcrawl.json")
	shipped, err := os.ReadFile(shippedPath)
	if err != nil {
		t.Fatalf("read shipped manifest: %v", err)
	}
	out := runMetadataApp(t)
	if runtime.GOOS != "linux" {
		var generated control.Manifest
		if err := json.Unmarshal(out, &generated); err != nil {
			t.Fatal(err)
		}
		generated.Paths.DefaultConfig = "~/.config/meetcrawl/config.toml"
		generated.Paths.DefaultDatabase = "~/.local/share/meetcrawl/meetcrawl.db"
		out, err = json.Marshal(generated)
		if err != nil {
			t.Fatal(err)
		}
	}
	if !jsonEqual(shipped, out) {
		t.Fatalf("shipped manifest differs from meetcrawl metadata --json\nshipped:\n%s\ncommand:\n%s", shipped, out)
	}
	var manifest control.Manifest
	if err := json.Unmarshal(shipped, &manifest); err != nil {
		t.Fatalf("parse shipped manifest: %v", err)
	}
	if err := validateManifestExported(manifest); err != nil {
		t.Fatal(err)
	}
}

func TestManifestSearchIsACapabilityNotARunnableCommand(t *testing.T) {
	manifest := mustManifest(t)
	if _, ok := manifest.Commands["search"]; ok {
		t.Fatal("search needs a query, which a manifest command cannot supply; list it as a capability only")
	}
	for _, capability := range manifest.Capabilities {
		if capability == "search" {
			return
		}
	}
	t.Fatal("search capability missing")
}

func mustManifest(t *testing.T) control.Manifest {
	t.Helper()
	cfg, configPath, err := mconfig.Load("")
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	return cli.ControlManifest(configPath, cfg)
}

func runMetadataApp(t *testing.T) []byte {
	t.Helper()
	var stdout bytes.Buffer
	app := cli.App{Stdout: &stdout}
	if err := app.Run(context.Background(), []string{"--json", "metadata"}); err != nil {
		t.Fatalf("meetcrawl metadata --json: %v", err)
	}
	return bytes.TrimSpace(stdout.Bytes())
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func validateManifestExported(m control.Manifest) error {
	return cli.ValidateManifest(m)
}

func manifestsEqual(a, b control.Manifest) bool {
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	return bytes.Equal(aj, bj)
}

func jsonEqual(a, b []byte) bool {
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		return false
	}
	aj, _ := json.Marshal(av)
	bj, _ := json.Marshal(bv)
	return bytes.Equal(aj, bj)
}

func TestMetadataAppRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var buf bytes.Buffer
	app := cli.App{Stdout: &buf}
	if err := app.Run(context.Background(), []string{"--json", "metadata"}); err != nil {
		t.Fatal(err)
	}
	var manifest control.Manifest
	if err := json.Unmarshal(buf.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.SchemaVersion != control.SchemaVersion {
		t.Fatalf("schema = %q", manifest.SchemaVersion)
	}
	if manifest.Binary.Name != "meetcrawl" {
		t.Fatalf("binary.name = %q, want meetcrawl", manifest.Binary.Name)
	}
}
