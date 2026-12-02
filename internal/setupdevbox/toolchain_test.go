package setupdevbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/truvity/ci-actions/internal/runcmd"
)

func TestGoVersions(t *testing.T) {
	for in, want := range map[string]goVersion{
		"go1.27.4": {1, 27, 4}, "1.27.4": {1, 27, 4}, "go1.27": {1, 27, 0}, "go1.27rc1": {1, 27, 0}, "1.27.1\n": {1, 27, 1},
	} {
		if got, ok := parseGoVersion(in); !ok || got != want {
			t.Errorf("%q: got %v %v, want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "go", "1", "devel +abc", "go1.x"} {
		if _, ok := parseGoVersion(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
	if !(goVersion{1, 27, 1}).less(goVersion{1, 27, 4}) || (goVersion{1, 28, 0}).less(goVersion{1, 27, 9}) || (goVersion{1, 27, 4}).less(goVersion{1, 27, 4}) {
		t.Error("ordering")
	}
	if got := (goVersion{1, 27, 0}).String(); got != "go1.27" {
		t.Errorf("%q", got)
	}
}

func TestRequiredGo(t *testing.T) {
	for _, c := range []struct {
		mod  string
		want goVersion
		ok   bool
	}{
		{"module x\n\ngo 1.27\n", goVersion{1, 27, 0}, true},
		{"module x\n\ngo 1.27.2\n\ntoolchain go1.27.4\n", goVersion{1, 27, 4}, true},
		{"module x\n\ngo 1.27.4 // pinned\n", goVersion{1, 27, 4}, true},
		{"module x\n", goVersion{}, false},
	} {
		got, ok := requiredGo([]byte(c.mod))
		if ok != c.ok || got != c.want {
			t.Errorf("%q: got %v %v, want %v %v", c.mod, got, ok, c.want, c.ok)
		}
	}
}

func TestGuardToolchain(t *testing.T) {
	write := func(x *h, rel, body string) {
		p := filepath.Join(x.env["GITHUB_WORKSPACE"], rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setup := func(have string) *h {
		x := newH(t)
		x.chdir()
		x.exec = func(c runcmd.Cmd) error { fmt.Fprint(c.Stdout, have+"\n"); return nil }
		return x
	}

	t.Run("no module: nothing said, devbox not asked", func(t *testing.T) {
		x := setup("go1.27.1")
		if err := GuardToolchain(context.Background(), x.e()); err != nil || x.out.String() != "" || len(x.calls) != 0 {
			t.Errorf("%v %q %v", err, x.out.String(), x.calls)
		}
	})
	t.Run("a toolchain line newer than devbox warns, naming the Go to pin", func(t *testing.T) {
		x := setup("go1.27.1")
		write(x, "go.mod", "module x\n\ngo 1.27\n\ntoolchain go1.27.4\n")
		_ = GuardToolchain(context.Background(), x.e())
		got := x.out.String()
		if !strings.HasPrefix(got, "::warning file=go.mod::go.mod (go1.27.4) ask for a newer Go than the devbox environment provides (go1.27.1)") || !strings.Contains(got, "Pin go1.27.4 in devbox.json") {
			t.Errorf("%q", got)
		}
		if len(x.calls) != 1 || !strings.HasSuffix(x.calls[0], "go env GOVERSION") {
			t.Errorf("%v", x.calls)
		}
	})
	t.Run("nested modules and no root go.mod (truvity/nexus)", func(t *testing.T) {
		x := setup("go1.27.1")
		write(x, "aws/go.mod", "module a\n\ngo 1.27.1\n")
		write(x, "org/go.mod", "module o\n\ngo 1.27.1\n\ntoolchain go1.27.4\n")
		write(x, "vault/go.mod", "module v\n\ngo 1.27.2\n")
		_ = GuardToolchain(context.Background(), x.e())
		got := x.out.String()
		if strings.Count(got, "::warning") != 1 || !strings.Contains(got, "org/go.mod (go1.27.4), vault/go.mod (go1.27.2)") || strings.Contains(got, "aws/go.mod") || !strings.Contains(got, "Pin go1.27.4") {
			t.Errorf("%q", got)
		}
	})
	t.Run("a module the devbox Go covers says nothing", func(t *testing.T) {
		x := setup("go1.27.4")
		write(x, "go.mod", "module x\n\ngo 1.27\n\ntoolchain go1.27.4\n")
		write(x, "sub/go.mod", "module s\n\ngo 1.26\n")
		_ = GuardToolchain(context.Background(), x.e())
		if x.out.String() != "" {
			t.Errorf("%q", x.out.String())
		}
	})
	t.Run("vendored, fixture and too-deep modules are ignored", func(t *testing.T) {
		x := setup("go1.27.1")
		write(x, "vendor/m/go.mod", "module v\n\ngo 1.99\n")
		write(x, "node_modules/m/go.mod", "module n\n\ngo 1.99\n")
		write(x, "a/testdata/go.mod", "module t\n\ngo 1.99\n")
		write(x, "a/b/c/go.mod", "module d\n\ngo 1.99\n")
		_ = GuardToolchain(context.Background(), x.e())
		if x.out.String() != "" {
			t.Errorf("%q", x.out.String())
		}
	})
	t.Run("devbox without go or a version it cannot read: a notice, never a failure", func(t *testing.T) {
		x := setup("")
		write(x, "go.mod", "module x\n\ngo 1.27.4\n")
		x.exec = func(c runcmd.Cmd) error { return errors.New("exit 127") }
		if err := GuardToolchain(context.Background(), x.e()); err != nil || !strings.HasPrefix(x.out.String(), "could not read the Go version of the devbox environment") || strings.Contains(x.out.String(), "::warning") {
			t.Errorf("%v %q", err, x.out.String())
		}
		x2 := setup("devel +abcdef")
		write(x2, "go.mod", "module x\n\ngo 1.27.4\n")
		if err := GuardToolchain(context.Background(), x2.e()); err != nil || !strings.Contains(x2.out.String(), "skipping the toolchain check") || strings.Contains(x2.out.String(), "::warning") {
			t.Errorf("%v %q", err, x2.out.String())
		}
	})
}
