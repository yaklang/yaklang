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

		libs, _, err := NewParser("pom.xml").Parse(fsio.New(fstest.MapFS{}), bytes.NewReader([]byte(raw)))
		if err != nil {
			t.Fatalf("active=%s: %v", tc.active, err)
		}
		var got string
		for _, lib := range libs {
			if lib.Name == "org.example:demo-lib" {
				got = lib.Version
			}
		}
		if got != tc.want {
			t.Fatalf("active=%s: resolved version %q, want %q", tc.active, got, tc.want)
		}
	}
}
