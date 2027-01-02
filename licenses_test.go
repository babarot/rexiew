package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	licensesPath = "THIRD_PARTY_LICENSES"
	licensesHead = `rexiew is under the MIT License, in the file LICENSE. The program also has in it
the code of others that is listed here, each followed by its license and the
notices that come with it.

go test -run TestThirdPartyLicenses -update writes this file.
`
)

// licenseFile is what a file with a license or a notice is called. ATTRIB is
// where a module tells what it has from others in turn.
var licenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|copyright|notice|attrib|authors)`)

// TestThirdPartyLicenses checks that the file that goes with the program has
// the license of everything that is built into it: licenses ask for that. The
// versions are not told, so that an update only has the file written again when
// a license changed.
func TestThirdPartyLicenses(t *testing.T) {
	want := thirdParty(t)
	got, err := os.ReadFile(licensesPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if string(got) == want {
		return
	}
	if *update {
		if err := os.WriteFile(licensesPath, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Errorf("%s does not have the licenses of what is built into rexiew now; run go test -run TestThirdPartyLicenses -update, and read what changed", licensesPath)
}

// thirdParty is what the file is to have.
func thirdParty(t *testing.T) string {
	t.Helper()
	files := map[string][]string{} // by module, each file once
	// These are the builds of a release.
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			for _, l := range golist(t, goos, arch) {
				module, dirs, _ := strings.Cut(l, "\t")
				root, dir, _ := strings.Cut(dirs, "\t")
				files[module] = append(files[module], licensesFrom(t, root, dir)...)
			}
		}
	}
	files["the Go standard library"] = goLicense(t)

	var b strings.Builder
	b.WriteString(licensesHead)
	for _, module := range slices.Sorted(maps.Keys(files)) {
		slices.Sort(files[module])
		all := slices.Compact(files[module])
		if len(all) == 0 {
			t.Errorf("%s has no file that looks like a license; find out what its license is", module)
		}
		for _, path := range all {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text := strings.Trim(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
			fmt.Fprintf(&b, "\n%[1]s\n%[2]s (%[3]s)\n%[1]s\n\n%[4]s\n", strings.Repeat("=", 80), module, filepath.Base(path), text)
		}
	}
	return b.String()
}

// golist gives the module, its folder and the folder of the package, for each
// package of others that is in a build.
func golist(t *testing.T, goos, arch string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-deps", "-f",
		`{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}{{"\t"}}{{.Module.Dir}}{{"\t"}}{{.Dir}}{{end}}{{end}}`, ".")
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+arch, "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list for %s/%s: %v", goos, arch, err)
	}
	// A package without a module leaves an empty line.
	return slices.DeleteFunc(strings.Split(string(out), "\n"), func(l string) bool { return l == "" })
}

// licensesFrom are the files with a license from the folder of a package up to
// that of its module: a part of a module can have one of its own.
func licensesFrom(t *testing.T, root, dir string) []string {
	t.Helper()
	var out []string
	for ; ; dir = filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Type().IsRegular() && licenseFile.MatchString(e.Name()) && filepath.Ext(e.Name()) != ".go" {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
		if dir == root {
			return out
		}
	}
}

// goLicense is the license of the Go that builds this. Some packages of Go
// leave it out.
func goLicense(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env: %v", err)
	}
	path := filepath.Join(strings.TrimSpace(string(out)), "LICENSE")
	if _, err := os.Stat(path); err != nil {
		if *update {
			t.Fatalf("this Go has no LICENSE to take: %v", err)
		}
		t.Skipf("this Go has no LICENSE to compare with: %v", err)
	}
	return []string{path}
}
