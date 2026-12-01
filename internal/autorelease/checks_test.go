package autorelease

import (
	"errors"
	"strings"
	"testing"
)

// declared is a CHANGELOG whose first heading declares v1.3.0: the tag names
// HEAD with no heading pull request, so only the checks stand in the way.
const declared = "# Changelog\n\n## v1.3.0\n\n- New.\n\n## v1.2.0\n\n- First."

func TestWaitsForRunningChecks(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.checks = []string{
		"1\tbuild\tin_progress\t\n1\tlint\tcompleted\tsuccess",
		"1\tbuild\tcompleted\tsuccess\n1\tlint\tcompleted\tsuccess",
	}
	must(t, r.run("WAIT_MINUTES=5"))
	if !r.hasTag("v1.3.0") || !r.onMaster("v1.3.0") {
		t.Fatalf("v1.3.0 not cut on master; log:\n%s", r.log.String())
	}
	if r.reads != 2 {
		t.Fatalf("read the checks %d times, want 2", r.reads)
	}
	if !strings.Contains(r.summary(), "are green") {
		t.Fatalf("summary does not say the checks are green:\n%s", r.summary())
	}
}

func TestFailedCheckCutsNoTag(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.checks = []string{"1\tbuild\tcompleted\tsuccess\n1\ttest\tcompleted\tfailure"}
	err := r.run("WAIT_MINUTES=5")
	if !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v, want ErrReported", err)
	}
	if r.hasTag("v1.3.0") {
		t.Fatal("v1.3.0 was cut although a check failed")
	}
	if !strings.Contains(r.log.String()+r.summary(), "test (failure)") {
		t.Fatalf("the failed check is not named; log:\n%s\nsummary:\n%s", r.log.String(), r.summary())
	}
}

func TestOwnRunIsNotWaitedFor(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	// Suite 99 is this run's own (the rig answers 99 for any run ID).
	r.checks = []string{"99\tauto-release / tag\tin_progress\t\n1\tbuild\tcompleted\tsuccess"}
	must(t, r.run("GITHUB_RUN_ID=12345", "WAIT_MINUTES=0"))
	if !r.hasTag("v1.3.0") {
		t.Fatalf("v1.3.0 not cut; the run waited for itself; log:\n%s", r.log.String())
	}
}

// A heading PR's merge starts a second run of this workflow, queued behind
// the first on the concurrency group: its check is pending until the first
// run ends, so waiting for it is a deadlock (observability v0.118.1, 12-01).
func TestRunQueuedBehindIsNotWaitedFor(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.siblings = []string{"98"}
	r.checks = []string{"98\ttag / tag-roster\tqueued\t\n1\tbuild\tcompleted\tsuccess"}
	must(t, r.run("GITHUB_RUN_ID=12345", "WAIT_MINUTES=0"))
	if !r.hasTag("v1.3.0") {
		t.Fatalf("v1.3.0 not cut; the run waited for a run of its own workflow; log:\n%s", r.log.String())
	}
}

// Another workflow's pending check is still waited for.
func TestOtherWorkflowsCheckIsStillWaitedFor(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.siblings = []string{"98"}
	r.checks = []string{"55\tci / test\tin_progress\t"}
	err := r.run("GITHUB_RUN_ID=12345", "WAIT_MINUTES=0")
	if !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v, want ErrReported (another workflow's check is running)", err)
	}
	if r.hasTag("v1.3.0") {
		t.Fatal("v1.3.0 was cut while another workflow's check was running")
	}
}

func TestChecksStillRunningAtTheDeadline(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.checks = []string{"1\tbuild\tqueued\t"}
	err := r.run("WAIT_MINUTES=0")
	if !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v, want ErrReported", err)
	}
	if r.hasTag("v1.3.0") {
		t.Fatal("v1.3.0 was cut while a check was still queued")
	}
}

func TestFailedCommitStatusCutsNoTag(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.status = "failure\t2"
	if err := r.run("WAIT_MINUTES=0"); !errors.Is(err, ErrReported) {
		t.Fatalf("err = %v, want ErrReported", err)
	}
	if r.hasTag("v1.3.0") {
		t.Fatal("v1.3.0 was cut although a commit status failed")
	}
}

func TestNoStatusesAtAllIsNotPending(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.status = "pending\t0"
	must(t, r.run("WAIT_MINUTES=0"))
	if !r.hasTag("v1.3.0") {
		t.Fatalf("v1.3.0 not cut; GitHub's pending-with-none was taken as running; log:\n%s", r.log.String())
	}
}

func TestSkippedAndNeutralPass(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.checks = []string{"1\tbuild\tcompleted\tsuccess\n1\tdeploy\tcompleted\tskipped\n1\tnote\tcompleted\tneutral"}
	must(t, r.run("WAIT_MINUTES=0"))
	if !r.hasTag("v1.3.0") {
		t.Fatalf("v1.3.0 not cut; log:\n%s", r.log.String())
	}
}

func TestWaitForChecksFalseTagsAtOnce(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.checks = []string{"1\ttest\tcompleted\tfailure"}
	must(t, r.run("WAIT_FOR_CHECKS=false"))
	if !r.hasTag("v1.3.0") {
		t.Fatal("v1.3.0 not cut with wait-for-checks false")
	}
	if r.reads != 0 {
		t.Fatalf("read the checks %d times with wait-for-checks false, want 0", r.reads)
	}
}

func TestUnreadableChecksTagAsBefore(t *testing.T) {
	r := newRig(t, declared, "v1.2.0")
	r.unreadable = true
	must(t, r.run("WAIT_MINUTES=5"))
	if !r.hasTag("v1.3.0") {
		t.Fatalf("v1.3.0 not cut; an unreadable check list stopped the release; log:\n%s", r.log.String())
	}
	if !strings.Contains(r.log.String(), "::warning::could not read the checks") {
		t.Fatalf("no warning about the unreadable checks; log:\n%s", r.log.String())
	}
}
