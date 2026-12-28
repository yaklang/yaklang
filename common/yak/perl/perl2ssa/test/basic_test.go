package test

import "testing"

func TestPerlBasicLiteralsAndOperators(t *testing.T) {
	checkPrintlnValue(t, `
my $a = 1 + 2 * 3;
my $b = (10 - 4) * 2;
my $c = 17 % 5;
my $d = -$a;
print $a;
print($b);
print $c;
print $d;
print(1 < 2 && 3 >= 3);
print(1 == 2 || 4 != 5);
print(2 > 1);
print "hello";
`, "7", "12", "2", "-7", "true", "true", "true", `"hello"`)
}

func TestPerlStringConcatAndInterpolation(t *testing.T) {
	checkPrintlnValue(t, `
my $name = "perl";
my $s = "hello $name";
my $t = "a" . "b";
print $s;
print $t;
`, `"hello perl"`, `"ab"`)
}

func TestPerlBooleansAndFunction(t *testing.T) {
	checkPrintlnValue(t, `
my $flag = 1 < 2;
print $flag;
print(3 == 3);
my $n = 2 + 3;
print $n;
`, "true", "true", "5")
}
