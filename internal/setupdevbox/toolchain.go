package setupdevbox

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// goVersion is a Go release as the three numbers of go1.27.4 (go1.27 is 1.27.0).
type goVersion [3]int

var goVersionRE = regexp.MustCompile(`^(?:go)?([0-9]+)\.([0-9]+)(?:\.([0-9]+))?(?:rc[0-9]+|beta[0-9]+)?$`)

func parseGoVersion(s string) (goVersion, bool) {
	m := goVersionRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return goVersion{}, false
	}
	var v goVersion
	for i := range v {
		if m[i+1] != "" {
			v[i], _ = strconv.Atoi(m[i+1])
		}
	}
	return v, true
}

func (v goVersion) less(o goVersion) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

func (v goVersion) String() string {
	if v[2] == 0 {
		return fmt.Sprintf("go%d.%d", v[0], v[1])
	}
	return fmt.Sprintf("go%d.%d.%d", v[0], v[1], v[2])
}

// goModules lists the go.mod files at the root and up to two directories
// down (the same reach as setup-cache's detection), leaving out vendored
// trees, fixtures, node_modules and .git.
func goModules(root string) []string {
	var mods []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "testdata":
				return filepath.SkipDir
			}
			if rel != "." && strings.Count(rel, string(filepath.Separator)) >= 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" {
			mods = append(mods, p)
		}
		return nil
	})
	sort.Strings(mods)
	return mods
}

var (
	toolchainRE = regexp.MustCompile(`(?m)^\s*toolchain\s+(go[0-9][^\s]*)\s*(?://.*)?$`)
	goDirRE     = regexp.MustCompile(`(?m)^\s*go\s+([0-9][^\s]*)\s*(?://.*)?$`)
)

// requiredGo is the Go a go.mod asks for: its toolchain line, else its go
// directive. ok is false for a file that names neither (or a version this
// parser does not know).
func requiredGo(modfile []byte) (goVersion, bool) {
	if m := toolchainRE.FindSubmatch(modfile); m != nil {
		if v, ok := parseGoVersion(string(m[1])); ok {
			return v, true
		}
	}
	if m := goDirRE.FindSubmatch(modfile); m != nil {
		return parseGoVersion(string(m[1]))
	}
	return goVersion{}, false
}

// GuardToolchain warns when a Go module of the repository asks for a newer Go
// than the devbox environment provides. The go command then downloads the
// toolchain it asks for (GOTOOLCHAIN=auto) in every job and rebuilds the
// standard library with it, which no cache of the pinned toolchain covers
// (truvity/nexus: org/go.mod said go1.27.4 while ci/devbox.json pinned
// go1.27.1; kernel's company validation did the same). The step only warns:
// a repository whose modules are older than the devbox Go, or that has no
// module, says nothing, and so does one whose devbox has no go.
func GuardToolchain(ctx context.Context, e Env) error {
	e.defaults()
	mods := goModules(".")
	if len(mods) == 0 {
		return nil
	}
	var out bytes.Buffer
	if err := e.devbox(ctx, &out, io.Discard, "go", "env", "GOVERSION"); err != nil {
		e.printf("could not read the Go version of the devbox environment (%v); skipping the toolchain check\n", err)
		return nil
	}
	have, ok := parseGoVersion(strings.TrimSpace(out.String()))
	if !ok {
		e.printf("the devbox environment's Go version %q is not one this check knows; skipping the toolchain check\n", strings.TrimSpace(out.String()))
		return nil
	}
	var newest goVersion
	var behind []string
	for _, m := range mods {
		b, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		want, ok := requiredGo(b)
		if !ok || !have.less(want) {
			continue
		}
		behind = append(behind, filepath.ToSlash(m)+" ("+want.String()+")")
		if newest.less(want) {
			newest = want
		}
	}
	if len(behind) > 0 {
		e.printf("::warning file=%s::%s ask for a newer Go than the devbox environment provides (%s): the go command downloads %s in every job and rebuilds the standard library with it. Pin %s in devbox.json, or lower the directive in the go.mod files.\n",
			strings.SplitN(behind[0], " ", 2)[0], strings.Join(behind, ", "), have, newest, newest)
	}
	return nil
}
