-module(collections).
-export([run/0]).

sum([]) ->
    0;
sum([Head | Tail]) ->
    Head + sum(Tail).

run() ->
    Items = [1, 2, 3],
    Pair = {ok, sum(Items)},
    {ok, Value} = Pair,
    println(Value),
    ok.
