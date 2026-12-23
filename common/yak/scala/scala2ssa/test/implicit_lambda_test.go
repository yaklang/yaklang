package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/scala/scala2ssa"
)

func TestScalaImplicitLambdas(t *testing.T) {
	for _, src := range []string{
		"object A { def f = run { implicit ctx => next(ctx) } }",
		"object A { def f = run(implicit ctx => next(ctx)) }",
		"object A { def f = run { implicit ctx: Context => next(ctx) } }",
		"object A { def f = run { implicit val n = 2; next(n) } }",
		"object A { def f = title.padTo(width, '─') }",
	} {
		_, err := scala2ssa.Frontend(src)
		require.NoError(t, err, src)
	}
	checkFreeValues(t, `
object Main {
  def outer(n: Int): Int => Int = {
    val target = { implicit x => x + n }
    target
  }
}`, "n")
}
