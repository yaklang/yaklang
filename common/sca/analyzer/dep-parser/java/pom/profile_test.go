package pom

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/yaklang/yaklang/common/sca/internal/fsio"
)

func TestDefaultProfileDependencyVersion(t *testing.T) {
	for _, tc := range []struct{ active, want string }{{"true", "3.2.2"}, {"false", "3.2.1"}} {
		const dep = "<groupId>commons-collections</groupId><artifactId>commons-collections</artifactId>"
		raw := "<project><dependencies><dependency>" + dep + "<version>3.2.1</version><scope>runtime</scope></dependency></dependencies><profiles><profile><activation><activeByDefault>" + tc.active + "</activeByDefault></activation><dependencies><dependency>" + dep + "<version>3.2.2</version></dependency></dependencies></profile></profiles></project>"
		p, err := parsePom(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		deps := p.Dependencies.Dependency
		if len(deps) != 1 || deps[0].Version != tc.want || deps[0].Scope != "runtime" {
			t.Fatalf("active=%s: %+v", tc.active, deps)
		}
	}
}

// resolvedDependencyVersion parses a POM through the public parser and returns
// the version the analyzer emits for one dependency.
func resolvedDependencyVersion(t *testing.T, raw, name string) string {
	t.Helper()
	libs, _, err := NewParser("pom.xml").Parse(fsio.New(fstest.MapFS{}), bytes.NewReader([]byte(raw)))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, lib := range libs {
		if lib.Name == name {
			return lib.Version
		}
	}
	return "<absent>"
}

// An active profile may override a property that a direct dependency uses for
// its version. Maven merges the profile before it interpolates, so the final
// dependency version must come from the profile value, not the project one.
func TestDefaultProfilePropertyResolvesDependencyVersion(t *testing.T) {
	const dep = "<groupId>org.example</groupId><artifactId>demo-lib</artifactId><version>${dep.version}</version>"
	for _, tc := range []struct{ active, want string }{{"true", "1.0"}, {"false", "2.0"}} {
		raw := "<project><modelVersion>4.0.0</modelVersion>" +
			"<groupId>com.example</groupId><artifactId>demo</artifactId><version>1.0.0</version>" +
			"<properties><dep.version>2.0</dep.version></properties>" +
			"<dependencies><dependency>" + dep + "</dependency></dependencies>" +
			"<profiles><profile><activation><activeByDefault>" + tc.active + "</activeByDefault></activation>" +
			"<properties><dep.version>1.0</dep.version></properties>" +
			"<dependencies><dependency>" + dep + "</dependency></dependencies>" +
			"</profile></profiles></project>"

		if got := resolvedDependencyVersion(t, raw, "org.example:demo-lib"); got != tc.want {
			t.Fatalf("active=%s: resolved version %q, want %q", tc.active, got, tc.want)
		}
	}
}

// A default profile may also manage the version of a dependency that declares
// none. The profile section must win over the project's own section, which is
// the order Maven uses when it merges the active profile.
func TestDefaultProfileDependencyManagementWins(t *testing.T) {
	const dep = "<groupId>org.example</groupId><artifactId>demo-lib</artifactId>"
	for _, tc := range []struct{ active, want string }{{"true", "1.0"}, {"false", "2.0"}} {
		raw := "<project><modelVersion>4.0.0</modelVersion>" +
			"<groupId>com.example</groupId><artifactId>demo</artifactId><version>1.0.0</version>" +
			"<dependencyManagement><dependencies><dependency>" + dep + "<version>2.0</version></dependency></dependencies></dependencyManagement>" +
			"<dependencies><dependency>" + dep + "</dependency></dependencies>" +
			"<profiles><profile><activation><activeByDefault>" + tc.active + "</activeByDefault></activation>" +
			"<dependencyManagement><dependencies><dependency>" + dep + "<version>1.0</version></dependency></dependencies></dependencyManagement>" +
			"</profile></profiles></project>"

		if got := resolvedDependencyVersion(t, raw, "org.example:demo-lib"); got != tc.want {
			t.Fatalf("active=%s: resolved version %q, want %q", tc.active, got, tc.want)
		}
	}
}

// Two default profiles may manage the same coordinate. Maven merges profiles in
// declaration order, so the later profile wins. The case runs both ways so the
// result stays tied to the order, not to a fixed profile position.
func TestDefaultProfileOrderDecidesManagedVersion(t *testing.T) {
	const dep = "<groupId>org.example</groupId><artifactId>demo-lib</artifactId>"
	profile := func(version string) string {
		return "<profile><activation><activeByDefault>true</activeByDefault></activation>" +
			"<dependencyManagement><dependencies><dependency>" + dep + "<version>" + version + "</version></dependency></dependencies></dependencyManagement>" +
			"</profile>"
	}
	for _, tc := range []struct {
		name          string
		first, second string
		want          string
	}{
		{"later profile wins", "1.0", "2.0", "2.0"},
		{"declaration order swapped", "2.0", "1.0", "1.0"},
	} {
		raw := "<project><modelVersion>4.0.0</modelVersion>" +
			"<groupId>com.example</groupId><artifactId>demo</artifactId><version>1.0.0</version>" +
			"<dependencies><dependency>" + dep + "</dependency></dependencies>" +
			"<profiles>" + profile(tc.first) + profile(tc.second) + "</profiles></project>"

		if got := resolvedDependencyVersion(t, raw, "org.example:demo-lib"); got != tc.want {
			t.Fatalf("%s: resolved version %q, want %q", tc.name, got, tc.want)
		}
	}
}
