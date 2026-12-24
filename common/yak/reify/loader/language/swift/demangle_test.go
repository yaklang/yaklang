package swift

import "testing"

func TestDemangleSwiftSymbols(t *testing.T) {
	for _, tc := range []struct {
		name     string
		display  string
		module   string
		receiver string
	}{
		{"$s4main3FooC3baryyF", "main.Foo.bar()", "main", "Foo"},
		{"$sSS6appendyySSF", "Swift.String.append()", "Swift", "String"},
		{"$s10Foundation12CharacterSetV22whitespacesAndNewlinesACvgZ", "static Foundation.CharacterSet.whitespacesAndNewlines.getter", "Foundation", "CharacterSet"},
		{"$s8Dispatch0A13WorkItemFlagsVMa", "type metadata accessor for Dispatch.DispatchWorkItemFlags", "Dispatch", "DispatchWorkItemFlags"},
		{"$sSeMp", "protocol descriptor for Swift.Decodable", "Swift", "Decodable"},
		{"$s4main19SleepHelperProtocolMp", "protocol descriptor for main.SleepHelperProtocol", "main", "SleepHelperProtocol"},
		{"$s4main13HelperServiceC6status5replyyySb_Sitc_tFTo", "@objc main.HelperService.status(reply:)", "main", "HelperService"},
		{"$s4main15machServiceNameSSvp", "main.machServiceName", "main", ""},
		{"$s10Foundation3URLV15fileURLWithPathACSSh_tcfC", "Foundation.URL.__allocating_init(fileURLWithPath:)", "Foundation", "URL"},
		{"$ss23CustomStringConvertibleP11descriptionSSvgTj", "dispatch thunk of Swift.CustomStringConvertible.description.getter", "Swift", "CustomStringConvertible"},
		{"$s4main16ListenerDelegateC8listener_25shouldAcceptNewConnectionSbSo13NSXPCListenerC_So15NSXPCConnectionCtF", "main.ListenerDelegate.listener(_, shouldAcceptNewConnection:)", "main", "ListenerDelegate"},
		{"$s10Foundation4DateV026timeIntervalSinceReferenceB0Sdvg", "Foundation.Date.timeIntervalSinceReferenceDate.getter", "Foundation", "Date"},
		{"$s10Foundation13__DataStorageC5bytes6lengthACSVSg_Sitcfc", "Foundation.__DataStorage.init(bytes:, length:)", "Foundation", "__DataStorage"},
		{"$s10Foundation13__DataStorageC9_capacitySivM", "Foundation.__DataStorage._capacity.modify", "Foundation", "__DataStorage"},
	} {
		got, ok := Demangle(tc.name)
		if !ok {
			t.Fatalf("Demangle(%q) failed", tc.name)
		}
		if got.Display != tc.display || got.Module != tc.module || got.Receiver != tc.receiver {
			t.Fatalf("Demangle(%q) = %+v, want display=%q module=%q receiver=%q", tc.name, got, tc.display, tc.module, tc.receiver)
		}
	}
	for _, raw := range []string{"_start", "plain_name", "$s", "not-swift"} {
		if _, ok := Demangle(raw); ok {
			t.Fatalf("Demangle(%q) unexpectedly succeeded", raw)
		}
	}
}

func TestDemangleSwiftTypesAndProtocols(t *testing.T) {
	for input, want := range map[string]string{
		"SS":           "Swift.String",
		"Si":           "Swift.Int",
		"SO":           "Swift.ObjectIdentifier",
		"So8NSObjectC": "__C.NSObject",
		"4main3FooC":   "main.Foo",
	} {
		got, ok := DemangleType(input)
		if !ok || got != want {
			t.Fatalf("DemangleType(%q) = %q, %v; want %q", input, got, ok, want)
		}
	}
	for input, want := range map[string]string{
		"$sSeMp":                         "Swift.Decodable",
		"$sSQMp":                         "Swift.Equatable",
		"$ss23CustomStringConvertibleMp": "Swift.CustomStringConvertible",
		"$s4main19SleepHelperProtocolMp": "main.SleepHelperProtocol",
	} {
		got, ok := ProtocolSymbolName(input)
		if !ok || got != want {
			t.Fatalf("ProtocolSymbolName(%q) = %q, %v; want %q", input, got, ok, want)
		}
	}
}
