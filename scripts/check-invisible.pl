#!/usr/bin/env perl
# Fails when a source file holds a raw invisible or control character:
# zero-width and bidi marks and isolates, word joiners, BOM, soft hyphen, tag
# characters, and C0 controls other than tab, LF and CR. Tests build such inputs from code points instead
# (docs/lessons.md, D2; DECISIONS #48).
#
# Usage: check-invisible.pl [file...]
# Without arguments it checks every tracked file and every untracked file git
# does not ignore, so node_modules/ stays out. ai-sessions/ is always
# skipped: raw session transcripts may legitimately contain these characters.
# A file given as an argument is skipped too when git ignores it.
use strict;
use warnings;

# git check-ignore never reports a tracked file. A failure, such as a path
# outside the repository, is not "ignored", so the file is checked.
my @files = grep {
    system('sh', '-c', 'git check-ignore -q -- "$1" 2>/dev/null', 'sh', $_) != 0
} @ARGV;
if (!@ARGV) {
    my $root = `git rev-parse --show-toplevel`;
    die "check-invisible: not in a git repository\n" if $? != 0;
    chomp $root;
    chdir $root or die "check-invisible: cannot cd to $root: $!\n";
    local $/ = "\0";
    for my $mode (['--cached'], ['--others', '--exclude-standard']) {
        open my $list, '-|', 'git', 'ls-files', '-z', @$mode
            or die "check-invisible: git ls-files: $!\n";
        push @files, map { chomp; $_ } <$list>;
        close $list or die "check-invisible: git ls-files @$mode failed\n";
    }
}

my $binary = qr/\.(?:png|jpe?g|gif|ico|webp|woff2?|ttf|otf|pdf|zip|gz)$/i;
my $invisible = qr/(
      \xE2\x80[\x8B-\x8F\xAA-\xAE]   # U+200B..200F, U+202A..202E
    | \xE2\x81[\xA0-\xA4\xA6-\xA9]    # U+2060..2064, U+2066..2069
    | \xF3\xA0[\x80\x81][\x80-\xBF]   # U+E0000..E007F
    | \xEF\xBB\xBF                   # U+FEFF
    | \xC2\xAD                       # U+00AD
    | [\x00-\x08\x0B\x0C\x0E-\x1F\x7F]
)/x;

my $found = 0;
for my $file (@files) {
    next if $file =~ m{(?:^|/)ai-sessions/} || $file =~ $binary || !-f $file;
    open my $handle, '<:raw', $file or die "check-invisible: $file: $!\n";
    while (my $line = <$handle>) {
        next unless $line =~ $invisible;
        my $bytes = join ' ', map { sprintf '%02X', ord } split //, $1;
        print STDERR "$file:$.: raw invisible or control character (bytes $bytes); build it from a code point instead\n";
        $found = 1;
    }
    close $handle;
}
exit $found;
