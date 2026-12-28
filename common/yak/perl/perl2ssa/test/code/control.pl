use strict;
use warnings;

my $x = 1;
if ($x < 3) {
    $x = 7;
} else {
    $x = 0;
}
unless ($x == 0) {
    print $x;
}
while ($x < 10) {
    $x = $x + 1;
}
for (my $i = 0; $i < 3; $i++) {
    print $i;
}
foreach my $item (1, 2, 3) {
    print $item;
}
