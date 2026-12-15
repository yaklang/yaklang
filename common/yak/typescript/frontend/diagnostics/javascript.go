package diagnostics

// JavaScriptSyntaxError is local to the SSA frontend. Use a code
// outside the TypeScript diagnostics table.
var JavaScriptSyntaxError = &Message{
	code: 100001, category: CategoryError, key: "JavaScript_syntax_error_0_100001", text: "JavaScript syntax error: {0}",
}
