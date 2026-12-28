-module(control).
-export([run/1]).

run(X) ->
    Y = case X of
            0 -> 1;
            _ -> X + 1
        end,
    Z = if
            Y > 2 -> Y;
            true -> 2
        end,
    F = fun(Value) -> Value + 1 end,
    println(F(Z)),
    Z.
