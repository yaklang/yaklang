use strict;
use warnings;

sub add {
    my ($a, $b) = @_;
    return $a + $b;
}

sub emit {
    my ($value) = @_;
    print $value;
}

my $result = add(1, 2);
emit($result);

my @items = (1, 2, 3);
my %settings = (mode => 'safe', count => 2);
print $items[0];
print $settings{mode};
