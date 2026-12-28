use strict;
use warnings;

my $name = 'perl';
my $single = 'a\nb';
my $double = "a\nb";
my $interpolated = "hello ${name}";
my $template = <<EOF;
value is $name
EOF
print $single;
print $double;
print $interpolated;
print $template;
