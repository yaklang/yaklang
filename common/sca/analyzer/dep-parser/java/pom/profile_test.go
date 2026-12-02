package pom

import (
	"strings"
	"testing"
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
