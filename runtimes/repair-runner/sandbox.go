package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"
)

const image = "sha256:d1bc0f00c05a24cd683dedbfc646002be4721ad993f09ea3f3188e55c2bfe319"

// The only writable build directory is a bounded tmpfs. Receive a length
// framed snapshot on stdin, never interpolate repository data into code.
const bootstrap = `
use strict;
sub read_limit {
 open(my $file,"<","/sys/fs/cgroup/".$_[0]) or die;
 my $value=<$file>;
 chomp $value;
 return $value;
}
die unless $> == 65534 && read_limit("cpu.max") eq "100000 100000"
 && read_limit("memory.max") eq "805306368" && read_limit("pids.max") eq "96";
open(my $status,"<","/proc/self/status") or die;
my $flags=join("",<$status>);
die unless $flags =~ /^NoNewPrivs:\s+1$/m && $flags =~ /^CapEff:\s+0+$/m
 && $flags =~ /^Seccomp:\s+2$/m;
umask 077;
mkdir "src" or die;
while (my $line=<STDIN>) {
 $line =~ m{^(src/[a-z][a-z0-9_]*\.go) ([0-9]+)$} or die;
 my ($name,$size)=($1,$2);
 open(my $file, ">", $name) or die;
 read(STDIN,my $data,$size)==$size or die;
 print $file $data or die;
 close($file) or die;
}
for my $pattern (@ARGV) {
 system {"/usr/local/go/bin/go"} "go","test","-json","-count=1","-timeout=60s","-run",$pattern,"./src";
 exit 10 if $? == 256;
 die if $? != 0;
}
`

type bounded struct{ data bytes.Buffer }

func (b *bounded) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > limit {
		return 0, fmt.Errorf("output limit")
	}
	return b.data.Write(p)
}

func sandbox(ctx context.Context, tmp string, s snapshot) (report []byte, passed []string, reclaimed bool) {
	docker := func(c context.Context, in []byte, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(c, "/usr/local/bin/docker", append([]string{"--host=unix:///var/run/docker.sock", "--config=" + tmp}, args...)...)
		cmd.Env = []string{"HOME=" + tmp, "PATH=/usr/bin:/bin"}
		cmd.Stdin = bytes.NewReader(in)
		var stdout bounded
		cmd.Stdout = &stdout
		cmd.WaitDelay = time.Second
		e := cmd.Run()
		return stdout.data.Bytes(), e
	}
	var in bytes.Buffer
	for name, b := range s.files {
		fmt.Fprintf(&in, "%s %d\n", name, len(b))
		in.Write(b)
	}
	var unit []string
	for _, t := range s.tests {
		if t != "TestRegression" {
			unit = append(unit, t)
		}
	}
	// Finish obtaining the resource ID even when cancellation races create.
	if ctx.Err() != nil {
		return nil, nil, true
	}
	create, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	raw, e := docker(create, nil, "create", "-i", "--pull=never", "--network=none", "--cgroupns=private", "--ipc=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user=65534:65534", "--cpus=1", "--memory=768m", "--memory-swap=768m", "--pids-limit=96", "--ulimit=nofile=512:512", "--log-driver=none",
		"--tmpfs=/tmp:rw,nosuid,nodev,exec,size=384m,mode=1777", "--workdir=/tmp",
		"-e", "HOME=/tmp", "-e", "GOCACHE=/tmp/cache", "-e", "GO111MODULE=off", "-e", "CGO_ENABLED=0", "-e", "GOPROXY=off", "-e", "GOTOOLCHAIN=local", "-e", "GOSUMDB=off",
		"--entrypoint=/usr/bin/perl", image, "-e", bootstrap, "^("+strings.Join(unit, "|")+")$", "^TestRegression$")
	id := strings.TrimSpace(string(raw))
	if e != nil || !match("^[a-f0-9]{64}$", id) {
		return nil, nil, false
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		removed, e := docker(cleanup, nil, "rm", "-f", "-v", id)
		if e != nil || strings.TrimSpace(string(removed)) != id {
			return
		}
		left, e := docker(cleanup, nil, "ps", "-aq", "--no-trunc", "--filter", "id="+id)
		reclaimed = e == nil && len(left) == 0
	}()
	// Check the actual container before sending source, including any
	// implicit volumes or mounts injected by the local engine.
	config, err := docker(ctx, nil, "inspect", "--format", "{{json .Mounts}}", id)
	var mounts []struct{ Type, Destination string }
	if err != nil || json.Unmarshal(config, &mounts) != nil {
		return nil, nil, false
	}
	for _, mount := range mounts {
		if mount.Type != "tmpfs" || mount.Destination != "/tmp" {
			return nil, nil, false
		}
	}
	log, err := docker(ctx, in.Bytes(), "start", "-ai", id)
	state, e := docker(ctx, nil, "inspect", "--format", "{{.State.Status}} {{.State.ExitCode}} {{.State.OOMKilled}}", id)
	if e != nil {
		return nil, nil, false
	}
	switch string(state) {
	case "exited 0 false\n":
		if err != nil {
			return nil, nil, false
		}
	case "exited 10 false\n":
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 10 {
			return nil, nil, false
		}
	default:
		return nil, nil, false
	}
	report, passed = verify(log, unit, string(state) == "exited 0 false\n")
	return
}

// Require completed test events, including all expected top-level names.
// Never publish untrusted stdout, panic text or source snippets.
func verify(log []byte, unit []string, success bool) ([]byte, []string) {
	passed := []string{}
	checks := []string{"unit", "regression"}
	expected := [][]string{unit, {"TestRegression"}}
	seen := map[string]bool{}
	var report bytes.Buffer
	failed := false
	for line := range bytes.Lines(log) {
		var event struct{ Action, Test string }
		if failed || len(passed) == 2 || json.Unmarshal(line, &event) != nil || event.Action == "skip" {
			return nil, nil
		}
		if event.Action != "pass" && event.Action != "fail" {
			continue
		}
		check := checks[len(passed)]
		if event.Test != "" {
			if strings.Contains(event.Test, "/") {
				continue
			}
			if !slices.Contains(expected[len(passed)], event.Test) || seen[event.Test] {
				return nil, nil
			}
			seen[event.Test] = true
			fmt.Fprintln(&report, check, event.Test, event.Action)
			if event.Action == "fail" {
				seen["failure"] = true
			}
			continue
		}
		fmt.Fprintln(&report, check, event.Action)
		if event.Action == "fail" {
			if !seen["failure"] {
				return nil, nil
			}
			failed = true
			continue
		}
		if seen["failure"] {
			return nil, nil
		}
		for _, test := range expected[len(passed)] {
			if !seen[test] {
				return nil, nil
			}
		}
		passed = append(passed, check)
	}
	if success != (len(passed) == 2) || failed == success {
		return nil, nil
	}
	return report.Bytes(), passed
}
