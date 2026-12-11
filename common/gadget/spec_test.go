package gadget

import (
	"strings"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	cases := map[string]string{
		"LaravelRCE1":         "laravelrce1",
		"Laravel/RCE1":        "laravelrce1",
		"laravel_rce-1":       "laravelrce1",
		"os.system":           "ossystem",
		"TypeConfuseDelegate": "typeconfusedelegate",
		"  Symfony/RCE14  ":   "symfonyrce14",
	}
	for in, want := range cases {
		if got := NormalizeName(in); got != want {
			t.Errorf("NormalizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

type mockProvider struct {
	specs []ChainSpec
}

func (m *mockProvider) Lang() string      { return "mock" }
func (m *mockProvider) Aliases() []string { return nil }
func (m *mockProvider) List() []ChainSpec { return m.specs }
func (m *mockProvider) Get(name string) (ChainSpec, bool) {
	return ChainSpec{}, false
}
func (m *mockProvider) Generate(name string, req *Request) ([]byte, error) {
	return nil, nil
}

func TestFormatChainList(t *testing.T) {
	p := &mockProvider{
		specs: []ChainSpec{
			{
				Name:   "DemoChain1",
				Family: "Demo",
				Desc:   "sample gadget",
				Params: []ParamSpec{
					{Name: "func", Required: true},
					{Name: "timestamp", Required: false},
				},
				Formatters: []string{"BinaryFormatter", "LOSFormatter"},
			},
		},
	}
	out := FormatChainList(p)
	for _, substr := range []string{"mock: 1 gadgets", "[Demo]", "DemoChain1", "(func, [timestamp])", "BinaryFormatter|LOSFormatter", "sample gadget"} {
		if !strings.Contains(out, substr) {
			t.Errorf("FormatChainList output missing %q:\n%s", substr, out)
		}
	}
}
