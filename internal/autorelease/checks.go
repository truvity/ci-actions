package autorelease

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// failedConclusions are the check-run conclusions that keep a commit from
// being released. success, neutral and skipped pass.
var failedConclusions = map[string]bool{
	"failure": true, "cancelled": true, "timed_out": true,
	"action_required": true, "startup_failure": true, "stale": true,
}

// checksState is one read of a commit's checks: the names still running and
// the names that failed.
type checksState struct {
	pending []string
	failed  []string
}

// readChecks reads the check runs and the commit statuses of target. Check
// runs of the suites in own (this workflow run's, and those of every other
// run of the same workflow on the same commit) are left out: the run that is
// tagging cannot wait for itself, nor for a run of its own workflow queued
// behind it (a heading PR's merge starts one, on the same concurrency group).
func (t *tagger) readChecks(target string, own map[string]bool) (checksState, error) {
	var s checksState
	o := t.o
	runs, err := t.run("gh", "api", "--paginate", "repos/"+o.Repo+"/commits/"+target+"/check-runs",
		"--jq", `.check_runs[] | [(.check_suite.id | tostring), .name, .status, (.conclusion // "")] | @tsv`)
	if err != nil {
		return s, unreadable{fmt.Errorf("gh api check-runs: %w", err)}
	}
	for _, l := range lines(runs) {
		f := strings.Split(l, "\t")
		if len(f) < 4 || own[f[0]] {
			continue
		}
		name, status, conclusion := f[1], f[2], f[3]
		switch {
		case status != "completed":
			s.pending = append(s.pending, name)
		case failedConclusions[conclusion]:
			s.failed = append(s.failed, name+" ("+conclusion+")")
		}
	}
	// Commit statuses (an external CI): "pending" with none at all is
	// GitHub's answer for a commit no status was ever set on.
	st, err := t.run("gh", "api", "repos/"+o.Repo+"/commits/"+target+"/status",
		"--jq", `[.state, (.total_count | tostring)] | @tsv`)
	if err != nil {
		return s, unreadable{fmt.Errorf("gh api status: %w", err)}
	}
	if f := strings.Split(strings.TrimSpace(st), "\t"); len(f) == 2 && f[1] != "0" {
		switch f[0] {
		case "pending":
			s.pending = append(s.pending, "commit statuses")
		case "failure", "error":
			s.failed = append(s.failed, "commit statuses ("+f[0]+")")
		}
	}
	sort.Strings(s.pending)
	sort.Strings(s.failed)
	return s, nil
}

// unreadable is a read of the checks that failed: most often a token
// without checks:read or statuses:read (the access-roster token asks only
// for what the step needed before v4.2.0).
type unreadable struct{ err error }

func (u unreadable) Error() string { return u.err.Error() }

// waitForChecks holds the tag until every check on target has finished
// green, outside this run's own suite. A failed check, or checks still
// running at the deadline, cut no tag: the release waits for the next run.
// When the checks cannot be read at all, it warns and tags at once, as the
// step did before: a token without the read must not stop every release.
func (t *tagger) waitForChecks(target, next string) error {
	o := t.o
	degrade := func(err error) error {
		fmt.Fprintf(o.Out, "::warning::could not read the checks on %s (%v): the token needs checks:read and statuses:read — tagging %s without waiting for them\n", target, err, next)
		t.summary(fmt.Sprintf("checks on %s unreadable with this token — tagged without waiting", target))
		return nil
	}
	own := map[string]bool{}
	if id := strings.TrimSpace(o.RunID); id != "" {
		out, err := t.run("gh", "api", "repos/"+o.Repo+"/actions/runs/"+id,
			"--jq", `[(.check_suite_id | tostring), (.workflow_id | tostring)] | @tsv`)
		if err != nil {
			return degrade(err)
		}
		f := strings.Split(strings.TrimSpace(out), "\t")
		if f[0] != "" {
			own[f[0]] = true
		}
		// Every other run of this workflow on the commit: a heading PR's
		// merge starts a second run, queued behind this one on the
		// concurrency group, and its check would otherwise be waited for
		// by the run that has to finish first.
		if len(f) == 2 && f[1] != "" {
			sib, err := t.run("gh", "api", "--paginate", "repos/"+o.Repo+"/actions/workflows/"+f[1]+"/runs?head_sha="+target+"&per_page=100",
				"--jq", `.workflow_runs[].check_suite_id | tostring`)
			if err != nil {
				fmt.Fprintf(o.Out, "::warning::could not list the runs of this workflow on %s (%v): runs queued behind this one are waited for\n", target, err)
			}
			for _, l := range lines(sib) {
				if l = strings.TrimSpace(l); l != "" {
					own[l] = true
				}
			}
		}
	}
	wait, err := strconv.Atoi(strings.TrimSpace(o.WaitMinutes))
	if err != nil {
		return fmt.Errorf("WAIT_MINUTES %q: %w", o.WaitMinutes, err)
	}
	poll := 30
	if o.PollSeconds != "" {
		if poll, err = strconv.Atoi(strings.TrimSpace(o.PollSeconds)); err != nil {
			return fmt.Errorf("POLL_SECONDS %q: %w", o.PollSeconds, err)
		}
	}
	short := target
	if len(short) > 12 {
		short = short[:12]
	}
	deadline := o.Now().Add(time.Duration(wait) * time.Minute)
	for {
		s, err := t.readChecks(target, own)
		if err != nil {
			var u unreadable
			if errors.As(err, &u) {
				return degrade(u.err)
			}
			return err
		}
		if len(s.failed) > 0 {
			return t.fail("checks failed on %s: %s — %s not cut; a later run releases once a commit is green", short, strings.Join(s.failed, ", "), next)
		}
		if len(s.pending) == 0 {
			t.summary(fmt.Sprintf("checks on %s are green", short))
			return nil
		}
		if !o.Now().Before(deadline) {
			return t.fail("checks still running on %s after %s minutes: %s — %s not cut; the next run tries again", short, o.WaitMinutes, strings.Join(s.pending, ", "), next)
		}
		o.Sleep(time.Duration(poll) * time.Second)
	}
}
