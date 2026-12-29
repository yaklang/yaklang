package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestRubyClassMethodsAndFields(t *testing.T) {
	checkSyntaxFlowContain(t, `
class Greeter
  attr_accessor :prefix
  def initialize(prefix)
    @prefix = prefix
  end

  def greet(name)
    return name
  end

  def self.kind
    return "greeter"
  end
end

class LoudGreeter < Greeter
  def shout(name)
    return greet(name)
  end
end

g = Greeter.new("hello")
puts g.greet(9)
puts Greeter.kind
l = LoudGreeter.new("hi")
puts l.greet(11)
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"9", "11", `"greeter"`},
	})
}

func TestRubyClassMethodSyntaxFlow(t *testing.T) {
	checkSyntaxFlow(t, `
module Helpers
  def self.double(x)
    return x * 2
  end
end

class Service
  class << self
    def name
      return "service"
    end
  end

  def run(value)
    return value
  end
end

s = Service.new
puts s.run(Helpers.double(21))
puts Service.name
`, `println(* #-> * as $source)`, map[string][]string{
		"source": {"21", "2", `"service"`},
	})
}

func TestRubyAttributeAccessorAndDefaults(t *testing.T) {
	code := `
class Box
  attr_accessor :value

  def initialize(value = 5)
    @value = value
  end
end

b = Box.new
b.value = 12
puts b.value
puts Box.new(8).value
`
	prog := parseRubyCode(t, code)
	require.NotEmpty(t, prog.Ref("Box"))
	checkSyntaxFlowContain(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"12", "8"},
	})
}

func TestRubyRescueEnsureAndModules(t *testing.T) {
	code := `
module Formatter
  def emit(value)
    return value
  end
end

class Service
  include Formatter

  def run
    begin
      puts 1
    rescue => error
      puts error
    ensure
      puts 99
    end
  end
end

Service.new.run
`
	prog := parseRubyCode(t, code)
	require.GreaterOrEqual(t, countRubyInstructions(prog, func(inst ssa.Instruction) bool {
		return inst.GetOpcode() == ssa.SSAOpcodeErrorHandler
	}), 1, "rescue should lower to an error handler")
	checkSyntaxFlowContain(t, code, `println(* #-> * as $source)`, map[string][]string{
		"source": {"1", "99"},
	})
}

func TestRubyClassBuildProject(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("models.rb", `
class Model
  def initialize(id)
    @id = id
  end

  def id
    @id
  end
end
`)
	vf.AddFile("main.rb", `
m = Model.new(42)
puts m.id
`)
	progs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithLanguage(ssaconfig.RUBY),
		ssaapi.WithMemory(),
	)
	require.NoError(t, err)
	require.NotEmpty(t, progs)
	for _, diag := range progs[0].GetErrors() {
		require.NotEqual(t, ssa.Error, diag.Kind, diag.String())
	}
	require.NotEmpty(t, progs[0].Ref("Model"))
}
