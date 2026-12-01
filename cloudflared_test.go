package meerkat

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The cloudflared the Enterprise image carries for the phone test address
// (MOBILE-08) is a RELEASE, pinned in docker/Dockerfile: Cloudflare's `latest`
// moves under every build, and a tunnel that changed between two builds of
// the same version of the gateway is a bug nobody can reproduce. The CI runs
// the binary of the built image and checks it answers exactly this version;
// this keeps the line itself from becoming `latest`, a branch or a typo.
func TestTheCloudflaredReleaseIsPinned(t *testing.T) {
	raw, err := os.ReadFile("docker/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^ARG CLOUDFLARED_VERSION=(\S*)$`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("docker/Dockerfile declares no ARG CLOUDFLARED_VERSION=<release>: the image's cloudflared is not pinned")
	}
	version := string(m[1])
	// Cloudflare's releases are YYYY.M.P: 2026.11.2.
	v := regexp.MustCompile(`^(20\d\d)\.(1[0-2]|[1-9])\.(\d+)$`).FindStringSubmatch(version)
	if v == nil {
		t.Fatalf("CLOUDFLARED_VERSION=%q is not a release of cloudflared (YYYY.M.P, such as 2026.11.2)", version)
	}
	if year, _ := strconv.Atoi(v[1]); year < 2026 {
		t.Fatalf("CLOUDFLARED_VERSION=%q is older than the phone test address itself", version)
	}
	if !regexp.MustCompile(`(?m)^FROM docker\.io/cloudflare/cloudflared:\$\{CLOUDFLARED_VERSION\} AS cloudflared$`).Match(raw) {
		t.Error("docker/Dockerfile no longer takes cloudflared from cloudflare/cloudflared:${CLOUDFLARED_VERSION}")
	}
	if !regexp.MustCompile(`(?m)^COPY --from=cloudflared /usr/local/bin/cloudflared /usr/local/bin/cloudflared$`).Match(raw) {
		t.Error("docker/Dockerfile no longer copies cloudflared to /usr/local/bin/cloudflared, where the gateway runs it")
	}
}
