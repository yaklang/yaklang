package test

import "testing"

func TestPerlArraysAndHashes(t *testing.T) {
	checkPrintlnValue(t, `
my @arr = (1, 2, 3);
print $arr[1];
$arr[0] = 9;
print $arr[0];
push(@arr, 4);
print $arr[3];
print pop(@arr);

my %h = (a => 10, "b" => 20);
print $h{a};
print $h{"b"};
$h{c} = 30;
print $h{c};

my $r = [5, 6];
print $r->[1];
my $hr = {x => 7};
print $hr->{x};
`, "2", "9", "4", "4", "10", "20", "30", "6", "7")
}

func TestPerlReferencesAndBuiltins(t *testing.T) {
	checkPrintlnValue(t, `
my $s = "abc";
print length($s);
my @vals = (3, 4);
my $n = shift(@vals);
print $n;
print scalar($s);
print ref($s);
my $k = 0;
my $r = $k || 8;
print $r;
`, "3", "3", `"abc"`, `"abc"`, "8")
	checkSyntaxFlowContain(t, `
my $k = 1;
my $t = $k ? 11 : 22;
print $t;
`, `println(* #-> * as $source)`, map[string][]string{"source": {"11", "22"}})
}
