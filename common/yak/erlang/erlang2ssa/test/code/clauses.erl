-module(clauses).
-export([fetch/1, pick/1]).

fetch(0) ->
    zero;
fetch(N) when N > 0 ->
    positive(N);
fetch(_) ->
    negative.

pick({tag, Value}) ->
    println(Value),
    Value;
pick([Head | _]) ->
    Head;
pick(_) ->
    0.
