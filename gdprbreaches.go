// Package gdprbreaches is GDPR personal data breaches (Arts. 33 and 34) for Laravel for Go:
// document every breach (Art. 33(5)), assess its risk, notify the supervisory authority within 72
// hours of becoming aware of it (a later notice needs the reasons for the delay), complete a
// phased notice (Art. 33(4)), communicate a high-risk breach to the data subjects or record why
// that isn't owed (Art. 34(3)), and list what's overdue (gdpr:breaches-overdue).
package gdprbreaches

import (
	"context"
	"fmt"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// Risk is the risk to the rights and freedoms of natural persons.
type Risk string

const (
	// Unlikely to result in a risk: document it (Art. 33(5)), no notification owed.
	Unlikely Risk = "unlikely"
	// Likely: notify the supervisory authority (Art. 33(1)).
	Likely Risk = "risk"
	// High: also communicate the breach to the data subjects (Art. 34(1)).
	High Risk = "high"
)

// Breach is a personal data breach (Art. 4(12)).
type Breach struct {
	ID          int64
	Title       string
	Description *string
	OccurredAt  *time.Time
	// DiscoveredAt is when the controller became aware: the 72 hours start here.
	DiscoveredAt time.Time
	DueAt        time.Time
	// Risk is nil while under assessment.
	Risk                   *Risk
	DataCategories         *db.JSON[[]string]
	AffectedSubjects       *int64
	AffectedRecords        *int64
	Consequences           *string
	Measures               *string
	AuthorityNotifiedAt    *time.Time
	AuthorityReference     *string
	DelayReason            *string
	FurtherInformationOwed bool
	FurtherInformationAt   *time.Time
	SubjectsNotifiedAt     *time.Time
	NoSubjectNoticeReason  *string
	ClosedAt               *time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func (Breach) TableName() string { return "gdpr_breaches" }

// OwesAuthorityNotice: open, not assessed yet or assessed as a risk, and the authority not
// notified.
func (b Breach) OwesAuthorityNotice() bool {
	return b.ClosedAt == nil && b.AuthorityNotifiedAt == nil && (b.Risk == nil || *b.Risk != Unlikely)
}

// OwesSubjectNotice: high risk and the data subjects neither told nor exempted (Art. 34(3)).
func (b Breach) OwesSubjectNotice() bool {
	return b.ClosedAt == nil && b.Risk != nil && *b.Risk == High && b.SubjectsNotifiedAt == nil && b.NoSubjectNoticeReason == nil
}

// OwesFurtherInformation: a phased notice still owes the rest of the information (Art. 33(4)).
func (b Breach) OwesFurtherInformation() bool {
	return b.FurtherInformationOwed && b.FurtherInformationAt == nil
}

func (b Breach) IsPending() bool {
	return b.ClosedAt == nil && (b.OwesAuthorityNotice() || b.OwesSubjectNotice() || b.OwesFurtherInformation())
}

func (b Breach) IsOverdue() bool { return b.OwesAuthorityNotice() && b.DueAt.Before(time.Now()) }

// Details are the optional details of a new breach.
type Details struct {
	Description      string
	OccurredAt       *time.Time
	DataCategories   []string
	AffectedSubjects *int64
	AffectedRecords  *int64
	Consequences     string
	Measures         string
}

// Notice is how the authority was notified.
type Notice struct {
	Reference string
	// At defaults to now.
	At *time.Time
	// DelayReason is required after the deadline (Art. 33(1)).
	DelayReason string
	// Phased: some information is still missing and will follow (Art. 33(4)).
	Phased bool
}

// Config is from GDPR_BREACHES_*.
type Config struct {
	// DeadlineHours: GDPR_BREACHES_DEADLINE_HOURS, default 72 (Art. 33(1)).
	DeadlineHours int
}

// DefaultConfig is the regulation's deadline.
func DefaultConfig() Config { return Config{DeadlineHours: 72} }

// Package registers the gdpr_breaches migration and gdpr:breaches-overdue.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register reads GDPR_BREACHES_*, adds the migration, the command and the service.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := DefaultConfig()
	cfg.DeadlineHours = app.Env().Int("GDPR_BREACHES_DEADLINE_HOURS", cfg.DeadlineHours)
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	app.Migrations(Migrations...)
	app.Commands(OverdueCommand{})
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// Deadline is the authority deadline of a breach the controller became aware of at discoveredAt.
func (p *Package) Deadline(discoveredAt time.Time) time.Time {
	return discoveredAt.Add(time.Duration(p.config.DeadlineHours) * time.Hour)
}

// Times are stored in UTC, so the queries compare like with like.
func at(ctx context.Context, t *time.Time) time.Time {
	if t == nil {
		return date.Now(ctx).UTC()
	}
	return t.UTC()
}

// Open registers a breach; discoveredAt nil = now: the 72-hour clock starts there.
func (p *Package) Open(ctx context.Context, title string, discoveredAt *time.Time, details Details) (Breach, error) {
	discovered := at(ctx, discoveredAt)
	b := Breach{Title: title, Description: opt(details.Description), DiscoveredAt: discovered,
		DueAt: p.Deadline(discovered).UTC(), AffectedSubjects: details.AffectedSubjects,
		AffectedRecords: details.AffectedRecords, Consequences: opt(details.Consequences), Measures: opt(details.Measures)}
	if details.OccurredAt != nil {
		occurred := details.OccurredAt.UTC()
		b.OccurredAt = &occurred
	}
	if details.DataCategories != nil {
		categories := db.NewJSON(details.DataCategories)
		b.DataCategories = &categories
	}
	err := model.Create(ctx, &b)
	return b, err
}

func measures(b *Breach, given string) *string {
	if given != "" {
		return &given
	}
	return b.Measures
}

// Assess records the risk assessment (and the measures, when not empty). Unlikely: no
// notification owed; keep the reasoning in the measures.
func (p *Package) Assess(ctx context.Context, b *Breach, risk Risk, measuresTaken string) error {
	return model.Update(ctx, b, db.Values{"risk": risk, "measures": measures(b, measuresTaken)})
}

// NotifyAuthority records the supervisory authority notice. After the deadline it needs a delay
// reason (Art. 33(1)).
func (p *Package) NotifyAuthority(ctx context.Context, b *Breach, notice Notice) error {
	notified := at(ctx, notice.At)
	reason := opt(strings.TrimSpace(notice.DelayReason))
	if notified.After(b.DueAt) && reason == nil {
		return fmt.Errorf("gdprbreaches: breach [%d] is notified after %d hours: give the reasons for the delay (Art. 33(1))", b.ID, p.config.DeadlineHours)
	}
	return model.Update(ctx, b, db.Values{"authority_notified_at": notified, "authority_reference": opt(notice.Reference),
		"delay_reason": reason, "further_information_owed": notice.Phased, "further_information_at": nil})
}

// SendFurtherInformation records that the rest of a phased notice was sent (Art. 33(4)); at nil =
// now.
func (p *Package) SendFurtherInformation(ctx context.Context, b *Breach, at_ *time.Time) error {
	if !b.FurtherInformationOwed {
		return fmt.Errorf("gdprbreaches: breach [%d] has no phased notice to complete", b.ID)
	}
	return model.Update(ctx, b, db.Values{"further_information_at": at(ctx, at_)})
}

// NotifySubjects records that the data subjects were told (Art. 34(1)); at nil = now.
func (p *Package) NotifySubjects(ctx context.Context, b *Breach, at_ *time.Time) error {
	return model.Update(ctx, b, db.Values{"subjects_notified_at": at(ctx, at_)})
}

// SkipSubjectNotice records why a high-risk breach needs no communication: encrypted data, risk
// no longer likely, or a public communication instead (Art. 34(3)(a) to (c)).
func (p *Package) SkipSubjectNotice(ctx context.Context, b *Breach, reason string) error {
	return model.Update(ctx, b, db.Values{"no_subject_notice_reason": reason})
}

// Close closes the breach; the risk must be assessed.
func (p *Package) Close(ctx context.Context, b *Breach, measuresTaken string) error {
	if b.Risk == nil {
		return fmt.Errorf("gdprbreaches: assess the risk of breach [%d] before closing it", b.ID)
	}
	return model.Update(ctx, b, db.Values{"closed_at": at(ctx, nil), "measures": measures(b, measuresTaken)})
}

type builder = model.Builder[Breach]

func owesAuthority(q *builder) *builder {
	return q.WhereNull("closed_at").WhereNull("authority_notified_at").
		WhereGroup(func(q *builder) *builder { return q.WhereNull("risk").OrWhere("risk", "<>", Unlikely) })
}

// Pending returns the open breaches owing a notice or the rest of a phased one, oldest deadline
// first.
func Pending(ctx context.Context) ([]Breach, error) {
	return model.Query[Breach]().WhereNull("closed_at").WhereGroup(func(q *builder) *builder {
		return q.WhereGroup(owesAuthority).
			OrWhereGroup(func(q *builder) *builder {
				return q.WhereEq("risk", High).WhereNull("subjects_notified_at").WhereNull("no_subject_notice_reason")
			}).
			OrWhereGroup(func(q *builder) *builder {
				return q.WhereEq("further_information_owed", true).WhereNull("further_information_at")
			})
	}).OrderBy("due_at").Get(ctx)
}

// Overdue returns the breaches not notified to the authority past their deadline, oldest first.
func Overdue(ctx context.Context) ([]Breach, error) {
	return owesAuthority(model.Query[Breach]()).Where("due_at", "<", at(ctx, nil)).OrderBy("due_at").Get(ctx)
}

// OverdueCommand is gdpr:breaches-overdue.
type OverdueCommand struct{}

func (OverdueCommand) Name() string { return "gdpr:breaches-overdue" }
func (OverdueCommand) Description() string {
	return "List breaches not notified to the supervisory authority within 72 hours"
}
func (OverdueCommand) Run(ctx context.Context, out *console.Console) error {
	breaches, err := Overdue(ctx)
	if err != nil {
		return err
	}
	if len(breaches) == 0 {
		out.Linef("No overdue breaches.")
		return nil
	}
	for _, b := range breaches {
		out.Linef("#%d %s: due %s", b.ID, b.Title, b.DueAt.Format(time.RFC3339))
	}
	out.Linef("%d breach(es) past the 72-hour deadline.", len(breaches))
	return nil
}

// Migrations creates gdpr_breaches; Register adds it.
var Migrations = []db.Migration{{Name: "2026_12_07_000000_create_gdpr_breaches_table", Run: func(ctx context.Context) error {
	return schema.Create(ctx, "gdpr_breaches", func(t *schema.Blueprint) {
		t.ID()
		t.String("title")
		t.Text("description").Nullable()
		t.Timestamp("occurred_at").Nullable()
		t.Timestamp("discovered_at")
		t.Timestamp("due_at").Index()
		t.String("risk").Length(10).Nullable()
		t.JSON("data_categories").Nullable()
		t.BigInteger("affected_subjects").Nullable()
		t.BigInteger("affected_records").Nullable()
		t.Text("consequences").Nullable()
		t.Text("measures").Nullable()
		t.Timestamp("authority_notified_at").Nullable()
		t.String("authority_reference").Nullable()
		t.Text("delay_reason").Nullable()
		t.Boolean("further_information_owed").Default(false)
		t.Timestamp("further_information_at").Nullable()
		t.Timestamp("subjects_notified_at").Nullable()
		t.Text("no_subject_notice_reason").Nullable()
		t.Timestamp("closed_at").Nullable()
		t.Timestamps()
	})
}}}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
