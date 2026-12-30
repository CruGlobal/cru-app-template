package opstest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// toolVersion returns the version .tool-versions pins for name.
func toolVersion(t *testing.T, name string) string {
	t.Helper()
	for _, line := range strings.Split(read(t, ".tool-versions"), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == name {
			return fields[1]
		}
	}
	t.Fatalf(".tool-versions has no %s line", name)
	return ""
}

// TestGoVersionHasOneSource: .tool-versions is the one place the Go version
// is chosen (CI, build.sh and Dependabot read it). Both go.mod files must
// say the same in their go line and carry no toolchain line, and
// tools/go.mod must pin the golangci-lint that .tool-versions names.
func TestGoVersionHasOneSource(t *testing.T) {
	golang := toolVersion(t, "golang")
	for _, path := range []string{"go.mod", "tools/go.mod"} {
		mod := read(t, path)
		goLine := regexp.MustCompile(`(?m)^go (\S+)$`).FindStringSubmatch(mod)
		if goLine == nil || goLine[1] != golang {
			t.Errorf("%s must say `go %s`, the golang line of .tool-versions; it has %q", path, golang, goLine)
		}
		if regexp.MustCompile(`(?m)^toolchain `).MatchString(mod) {
			t.Errorf("%s has a toolchain line; .tool-versions is the one Go version source", path)
		}
	}
	lint := toolVersion(t, "golangci-lint")
	if want := "\tgithub.com/golangci/golangci-lint/v2 v" + lint + " "; !strings.Contains(read(t, "tools/go.mod"), want) {
		t.Errorf("tools/go.mod must require golangci-lint v%s, the version in .tool-versions", lint)
	}
}

// TestDockerfile pins what makes the image safe to ship: it is built with
// the Go version of .tool-versions, it runs as a non-root user on a base
// with no shell, its CMD is the binary (no ENTRYPOINT, so an ECS or Cloud
// Run `command` replaces it whole), it ends with the four lines every Cru
// image ends with, and the build context is an allow-list.
func TestDockerfile(t *testing.T) {
	dockerfile := read(t, "Dockerfile")
	if want := "ARG GO_VERSION=" + toolVersion(t, "golang") + "\n"; !strings.Contains(dockerfile, want) {
		t.Errorf("the Dockerfile must hold %q, the golang line of .tool-versions", strings.TrimSpace(want))
	}
	for _, want := range []string{
		"golang:${GO_VERSION}-trixie AS build\n",
		"CGO_ENABLED=0 GOTOOLCHAIN=local",
		"\nFROM gcr.io/distroless/static-debian13:nonroot\n",
		"\nCOPY --from=build /out/server /server\n",
		"\nENV APP_ENV=production\n",
		"\nCMD [\"/server\"]\n",
	} {
		if !strings.Contains(dockerfile, want) {
			t.Errorf("the Dockerfile must hold %q", strings.TrimSpace(want))
		}
	}
	if regexp.MustCompile(`(?m)^ENTRYPOINT`).MatchString(dockerfile) {
		t.Error("the Dockerfile must not set an ENTRYPOINT: an ECS `command` only replaces CMD")
	}
	var instructions []string
	for _, line := range strings.Split(dockerfile, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			instructions = append(instructions, line)
		}
	}
	ending := []string{`ARG GIT_SHA=""`, "ENV GIT_SHA=${GIT_SHA}", `ARG VERSION="dev"`, "ENV DD_VERSION=${VERSION}"}
	if len(instructions) < len(ending) || !slices.Equal(instructions[len(instructions)-len(ending):], ending) {
		t.Errorf("the Dockerfile must end with these four lines, in this order: %q", ending)
	}
	// The runtime stage is the last FROM; nothing after it may change the user.
	runtime := dockerfile[strings.LastIndex(dockerfile, "\nFROM "):]
	if strings.Contains(runtime, "\nUSER ") {
		t.Error("the runtime stage must keep the base image's non-root user")
	}

	ignore := read(t, ".dockerignore")
	var rules []string
	for _, line := range strings.Split(ignore, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			rules = append(rules, line)
		}
	}
	if len(rules) == 0 || rules[0] != "*" {
		t.Errorf(".dockerignore must start by leaving everything out (`*`); its rules are %q", rules)
	}
	for _, rule := range rules {
		if strings.HasPrefix(rule, "!") && (strings.Contains(rule, ".env") || strings.Contains(rule, ".git")) {
			t.Errorf(".dockerignore lets %q into the image", rule)
		}
	}

	build := read(t, "build.sh")
	for _, want := range []string{"docker buildx build $DOCKER_ARGS", `awk '$1 == "golang" { print $2 }' .tool-versions`} {
		if !strings.Contains(build, want) {
			t.Errorf("build.sh must hold %q", want)
		}
	}
	info, err := os.Stat(filepath.Join(root, "build.sh"))
	if err != nil {
		t.Errorf("build.sh: %v", err)
	} else if info.Mode()&0o111 == 0 {
		t.Error("build.sh is not executable")
	}
}

// TestPipelineWorkflow pins the template's deploy workflow as bin/use-stack
// left it: it builds through build-candidate with the type chosen at
// activation (ecs or cloudrun, read from the file, not assumed), and the
// template repository's own guard is gone.
func TestPipelineWorkflow(t *testing.T) {
	workflow := read(t, ".github/workflows/pipeline-v2.yml")
	if !regexp.MustCompile(`\n      type: (ecs|cloudrun)\n`).MatchString(workflow) {
		t.Error("pipeline-v2.yml must pass `type: ecs` or `type: cloudrun` to build-candidate")
	}
	for _, want := range []string{
		"\n    uses: CruGlobal/.github/.github/workflows/build-candidate.yml@v2\n",
		"\n    needs: build\n",
		"\npermissions: {}\n",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("pipeline-v2.yml must hold %q", strings.TrimSpace(want))
		}
	}
	// The placeholder prefix is split so this file does not hold it.
	for _, banned := range []string{"CRU-TEMPLATE-GUARD", "__" + "CRU_"} {
		if strings.Contains(workflow, banned) {
			t.Errorf("pipeline-v2.yml still holds %q: bin/use-stack did not finish", banned)
		}
	}
}
