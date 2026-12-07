package gdprbreaches_test

import (
	"context"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"github.com/jeffersongoncalves/laravel-go-gdpr-breaches"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func at(value string) time.Time { return must(time.Parse(time.RFC3339, value)) }

func newApp(t *testing.T) (*laraveltest.Client, context.Context, *gdprbreaches.Package) {
	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{gdprbreaches.New()},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase)
	ctx := client.Context()
	return client, ctx, gdprbreaches.From(ctx)
}

func TestLateNoticesNeedAReasonAndPhasedNoticesAreTracked(t *testing.T) {
	client, ctx, breaches := newApp(t)
	discovered := at("2026-01-05T10:00:00Z")
	if due := breaches.Deadline(discovered); !due.Equal(at("2026-01-08T10:00:00Z")) {
		t.Errorf("due = %v", due)
	}
	subjects := int64(1200)
	leak := must(breaches.Open(ctx, "Leaked backup", &discovered, gdprbreaches.Details{
		DataCategories: []string{"email", "password"}, AffectedSubjects: &subjects}))
	if !leak.IsOverdue() || len(must(gdprbreaches.Overdue(ctx))) != 1 {
		t.Fatal("not assessed yet still owes the notice")
	}
	client.Command("gdpr:breaches-overdue").AssertSuccessful().
		AssertOutputContains("1 breach(es) past the 72-hour deadline.")
	if breaches.Close(ctx, &leak, "") == nil {
		t.Error("assess first")
	}

	ok(t, breaches.Assess(ctx, &leak, gdprbreaches.High, "Rotated credentials"))
	late := at("2026-01-09T10:00:00Z")
	notice := gdprbreaches.Notice{Reference: "DPA-123", At: &late}
	if breaches.NotifyAuthority(ctx, &leak, notice) == nil {
		t.Error("after 72 hours without a reason")
	}
	notice.DelayReason, notice.Phased = "Forensics took four days", true
	ok(t, breaches.NotifyAuthority(ctx, &leak, notice))
	if len(must(gdprbreaches.Overdue(ctx))) != 0 {
		t.Error("notified")
	}
	if !leak.OwesFurtherInformation() || !leak.OwesSubjectNotice() {
		t.Error("phased, high risk")
	}
	ok(t, breaches.SendFurtherInformation(ctx, &leak, nil))
	if !leak.IsPending() {
		t.Error("subjects not told yet")
	}
	ok(t, breaches.NotifySubjects(ctx, &leak, nil))
	if len(must(gdprbreaches.Pending(ctx))) != 0 {
		t.Error("nothing owed")
	}
	ok(t, breaches.Close(ctx, &leak, ""))
	if leak.Measures == nil || *leak.Measures != "Rotated credentials" {
		t.Errorf("measures = %v", leak.Measures)
	}

	lost := must(breaches.Open(ctx, "Lost encrypted laptop", nil, gdprbreaches.Details{}))
	if breaches.SendFurtherInformation(ctx, &lost, nil) == nil {
		t.Error("no phased notice")
	}
	ok(t, breaches.Assess(ctx, &lost, gdprbreaches.High, ""))
	ok(t, breaches.NotifyAuthority(ctx, &lost, gdprbreaches.Notice{}))
	if len(must(gdprbreaches.Pending(ctx))) != 1 {
		t.Error("subjects owed")
	}
	ok(t, breaches.SkipSubjectNotice(ctx, &lost, "Full-disk encryption (Art. 34(3)(a))"))
	if len(must(gdprbreaches.Pending(ctx))) != 0 {
		t.Error("exempted")
	}

	minor := must(breaches.Open(ctx, "Misdirected email", nil, gdprbreaches.Details{}))
	ok(t, breaches.Assess(ctx, &minor, gdprbreaches.Unlikely, "Recipient deleted it"))
	if minor.IsPending() {
		t.Error("unlikely risk: documented only")
	}
	if n := must(model.Query[gdprbreaches.Breach]().Count(ctx)); n != 3 {
		t.Errorf("breaches = %d", n)
	}
}
