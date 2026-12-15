#!/bin/sh
# Gives every file of the checkout, and the built client, a modification time
# that follows from its content, so that go test can reuse a result.
#
# go test keeps a package's result only while the files its tests open inside
# the module are the same, and it checks a file by its size and modification
# time, not its content. A fresh checkout dates every file now, so a package
# that reads one of its own files, its testdata or a folder listing ran again
# on every run, even with the cache restored and nothing changed. A time taken
# from the content changes when the content does, and stays the same across
# checkouts when it does not. Folders, whose listings go test also checks, get
# one fixed time; their entries' names and times are what change.
#
# The times fall between 2000 and 2009, well before the two seconds go test
# waits before it trusts a new file.
set -eu
{
	git ls-files -z
	find ide/internal/webui/dist -type f -print0 2>/dev/null || true
} | perl -0 -MDigest::MD5 -MFile::Basename -e '
	my $year2000 = 946684800;
	my %dirs;
	while (my $f = <STDIN>) {
		chomp $f;
		next unless -f $f && !-l $f;
		open my $h, "<:raw", $f or die "$f: $!";
		my $t = $year2000 + hex substr(Digest::MD5->new->addfile($h)->hexdigest, 0, 7);
		close $h;
		utime $t, $t, $f or die "$f: $!";
		for (my $d = dirname $f; $d ne "." && !$dirs{$d}; $d = dirname $d) { $dirs{$d} = 1 }
	}
	$dirs{"."} = 1;
	utime $year2000, $year2000, $_ or die "$_: $!" for keys %dirs;
'
