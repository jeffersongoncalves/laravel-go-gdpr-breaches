![Laravel Go GDPR Breaches](banners/laravel-go-gdpr-breaches.png)

# Laravel Go GDPR Breaches

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-gdpr-breaches?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-gdpr-breaches/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-gdpr-breaches/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-gdpr-breaches/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-gdpr-breaches?style=flat-square)](LICENSE.md)

GDPR personal data breaches (Arts. 33 and 34) for [Laravel for Go](https://go.laravel.com): document every breach (Art. 33(5)), assess its risk, notify the supervisory authority within 72 hours of becoming aware of it (a later notice needs the reasons for the delay), complete a phased notice (Art. 33(4)), communicate a high-risk breach to the data subjects or record why that isn't owed (Art. 34(3)), and list what's overdue (`gdpr:breaches-overdue`).

Go port of [jeffersongoncalves/laravel-gdpr-breaches](https://github.com/jeffersongoncalves/laravel-gdpr-breaches).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-gdpr-breaches
```

```go
import "github.com/jeffersongoncalves/laravel-go-gdpr-breaches"

laravel.Options{
	Packages: []laravel.Package{gdprbreaches.New()}, // gdpr_breaches migration + gdpr:breaches-overdue
}
```

| Env | Default | |
|---|---|---|
| `GDPR_BREACHES_DEADLINE_HOURS` | `72` | Supervisory authority notice (Art. 33(1)) |

## Usage

```go
br := gdprbreaches.From(r)

leak, err := br.Open(r, "Leaked backup", nil, gdprbreaches.Details{ // aware now
	DataCategories: []string{"email", "password"},
})
br.Assess(r, &leak, gdprbreaches.High, "Rotated credentials")     // Unlikely, Likely, High
br.NotifyAuthority(r, &leak, gdprbreaches.Notice{
	Reference:   "DPA-123",
	DelayReason: "Forensics took four days", // required after the deadline
	Phased:      true,                       // more information follows (Art. 33(4))
})
br.SendFurtherInformation(r, &leak, nil)
br.NotifySubjects(r, &leak, nil)                                  // or SkipSubjectNotice(r, &leak, reason)
br.Close(r, &leak, "")                                            // risk must be assessed

leak.IsPending(); leak.IsOverdue(); leak.OwesSubjectNotice(); leak.OwesFurtherInformation()
gdprbreaches.Pending(r)                                           // owing any notice
gdprbreaches.Overdue(r)                                           // authority not notified past due_at
br.Deadline(discoveredAt)
```

```bash
your-app gdpr:breaches-overdue
```

Every function returns an `error` (late notice without a reason, closing before assessing, further information without a phased notice, query errors). Differences from the PHP package: no notifications or events (check `Overdue` from your own schedule).

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
