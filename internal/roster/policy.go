package roster

import "fmt"

// Statutory floors from the Labor Code of the Philippines (Presidential Decree
// No. 442, as amended). They are floors, not rates: a collective agreement or a
// company policy may pay more and many BPOs do, which is why every one of them
// is an editable setting in this tool and these constants are only the default
// and the warning line.
//
// Each is cited by the article that sets it. Nothing here invents a figure: the
// amounts below are the percentages those articles state. Anything this tool is
// not sure of — which days are holidays in a given year, what a particular
// employer's own rate is — is left to the user to enter.
const (
	// NightDiffFloorBP is the night shift differential: not less than ten per
	// cent of the regular wage for each hour worked between ten o'clock in the
	// evening and six o'clock in the morning. Labor Code, Article 86.
	NightDiffFloorBP = 1000
	// NightWindowStart and NightWindowEnd are that article's window.
	NightWindowStart = 22 * 60
	NightWindowEnd   = 6 * 60
	// OvertimeFloorBP is the overtime premium: work beyond eight hours a day
	// is paid the regular wage plus at least twenty-five per cent.
	// Labor Code, Article 87.
	OvertimeFloorBP = 2500
	// RestDayOvertimeFloorBP is overtime worked on a rest day or a holiday:
	// the rate for the first eight hours on that day plus at least thirty per
	// cent of it. Labor Code, Article 87.
	RestDayOvertimeFloorBP = 3000
	// RestDayPremiumFloorBP is work on a scheduled rest day or a special day:
	// the regular wage plus at least thirty per cent. Labor Code, Article 93.
	RestDayPremiumFloorBP = 3000
	// RegularHolidayFloorBP is work on a regular holiday: twice the regular
	// rate, that is the regular wage plus one hundred per cent.
	// Labor Code, Article 94.
	RegularHolidayFloorBP = 10000
	// SpecialRestDayFloorBP is work on a special day that is also the
	// scheduled rest day: the regular wage plus at least fifty per cent.
	// Labor Code, Article 93(c); long-standing, no start date.
	// https://lawphil.net/statutes/presdecs/pd1974/pd_442_1974.html
	SpecialRestDayFloorBP = 5000
	// HolidayRestDayFloorBP is work on a regular holiday that is also the
	// scheduled rest day: at least thirty per cent more on top of the holiday
	// rate, so 200% x 130% = 260%. Long-standing; set out in DOLE's holiday
	// pay rules rather than in the text of Article 94.
	// https://newsinfo.inquirer.net/2018824/dole-releases-pay-rules-for-2025-holidays-special-days
	// https://cda.gov.ph/wp-content/uploads/2019/07/coopsday-DOLE-BWC-FAQs-on-Labor-Standards.pdf
	HolidayRestDayFloorBP = 3000
	// NormalDayFloorMinutes is the normal hours of work: not exceeding eight
	// hours a day. Labor Code, Article 83.
	NormalDayFloorMinutes = 8 * 60
	// MealPeriodFloorMinutes is the meal period: not less than sixty minutes
	// time-off for the regular meal. Labor Code, Article 85.
	MealPeriodFloorMinutes = 60
	// WeeklyRestDays is the rest period: not less than twenty-four consecutive
	// hours after every six consecutive normal working days.
	// Labor Code, Article 91.
	WeeklyRestAfterDays = 6
)

// Policy is every number the arithmetic in this tool depends on, all of them
// the shop's own to set.
//
// The rates default to the statutory floors and the tool says so beside each
// one; the grace windows and the adherence target are management choices with
// no statutory basis at all and are labelled that way. Nothing here is a
// deduction from wages: a late login costs adherence, which is a management
// measure, and the minutes actually worked are what feed pay.
type Policy struct {
	// HomeZone is where the agents are. The night window is measured in it,
	// because that is where the employee is working the night.
	HomeZone string `json:"homeZone"`

	// Grace windows — management practice, no statutory basis.
	LateGraceMinutes        int `json:"lateGraceMinutes"`
	EarlyLogoutGraceMinutes int `json:"earlyLogoutGraceMinutes"`
	EarlyLoginMinutes       int `json:"earlyLoginMinutes"`
	OvertimeGraceMinutes    int `json:"overtimeGraceMinutes"`

	// AdherenceTargetBP is the target, in basis points: 9000 is 90.00%.
	AdherenceTargetBP int `json:"adherenceTargetBp"`
	// IntervalMinutes is the reporting bucket, thirty minutes by convention.
	IntervalMinutes int `json:"intervalMinutes"`

	// BackdateGraceMinutes is how long after an event it may still be entered
	// without a reason. Past it the entry is marked back-dated and the reason
	// is required.
	BackdateGraceMinutes int `json:"backdateGraceMinutes"`
	// FutureGraceMinutes allows for a clock that is a minute or two out.
	FutureGraceMinutes int `json:"futureGraceMinutes"`

	// Pay rules. The defaults are the statutory floors.
	NormalDayMinutes int         `json:"normalDayMinutes"`
	NightWindow      DailyWindow `json:"nightWindow"`

	NightDiffBP       int `json:"nightDiffBp"`
	OvertimeBP        int `json:"overtimeBp"`
	RestDayOvertimeBP int `json:"restDayOvertimeBp"`
	RestDayPremiumBP  int `json:"restDayPremiumBp"`
	SpecialDayBP      int `json:"specialDayBp"`
	RegularHolidayBP  int `json:"regularHolidayBp"`

	// SpecialRestDayBP is the premium when a special day falls on the rest
	// day; HolidayRestDayBP is what a regular holiday on the rest day adds on
	// top of the holiday rate. A file saved before 22 December 2026 has
	// neither. They then stay at nought, those days keep the amount they
	// always came to, and the interface asks the shop to take the figures.
	SpecialRestDayBP int `json:"specialRestDayBp"`
	HolidayRestDayBP int `json:"holidayRestDayBp"`
}

// RestDayRatesMissing reports whether the file predates the rates for a
// special day or a regular holiday that falls on the rest day.
func (p Policy) RestDayRatesMissing() bool {
	return p.SpecialRestDayBP <= 0 || p.HolidayRestDayBP <= 0
}

// TakeRestDayRates fills in whichever of those two rates is missing with the
// statutory floor and leaves every other setting as it is.
func (p Policy) TakeRestDayRates() Policy {
	if p.SpecialRestDayBP <= 0 {
		p.SpecialRestDayBP = SpecialRestDayFloorBP
	}
	if p.HolidayRestDayBP <= 0 {
		p.HolidayRestDayBP = HolidayRestDayFloorBP
	}
	return p
}

// DefaultPolicy is the statutory floors and the conventional reporting choices.
func DefaultPolicy() Policy {
	return Policy{
		HomeZone:                HomeZone,
		LateGraceMinutes:        5,
		EarlyLogoutGraceMinutes: 5,
		EarlyLoginMinutes:       15,
		OvertimeGraceMinutes:    15,
		AdherenceTargetBP:       9000,
		IntervalMinutes:         30,
		BackdateGraceMinutes:    120,
		FutureGraceMinutes:      2,
		NormalDayMinutes:        NormalDayFloorMinutes,
		NightWindow:             DailyWindow{Start: NightWindowStart, End: NightWindowEnd},
		NightDiffBP:             NightDiffFloorBP,
		OvertimeBP:              OvertimeFloorBP,
		RestDayOvertimeBP:       RestDayOvertimeFloorBP,
		RestDayPremiumBP:        RestDayPremiumFloorBP,
		SpecialDayBP:            RestDayPremiumFloorBP,
		RegularHolidayBP:        RegularHolidayFloorBP,
		SpecialRestDayBP:        SpecialRestDayFloorBP,
		HolidayRestDayBP:        HolidayRestDayFloorBP,
	}
}

// Normalise fills in anything a data file left empty with the default, so an
// older file or a hand-edited one cannot produce a zero rate that quietly pays
// nobody their night differential. The two rest-day-on-a-holiday rates are left
// at nought on purpose: filling them in here would change saved pay silently.
func (p Policy) Normalise() Policy {
	d := DefaultPolicy()
	if p.HomeZone == "" {
		p.HomeZone = d.HomeZone
	}
	if p.AdherenceTargetBP <= 0 {
		p.AdherenceTargetBP = d.AdherenceTargetBP
	}
	if p.IntervalMinutes <= 0 {
		p.IntervalMinutes = d.IntervalMinutes
	}
	if p.BackdateGraceMinutes <= 0 {
		p.BackdateGraceMinutes = d.BackdateGraceMinutes
	}
	if p.FutureGraceMinutes <= 0 {
		p.FutureGraceMinutes = d.FutureGraceMinutes
	}
	if p.NormalDayMinutes <= 0 {
		p.NormalDayMinutes = d.NormalDayMinutes
	}
	if p.NightWindow.Start == 0 && p.NightWindow.End == 0 {
		p.NightWindow = d.NightWindow
	}
	if p.NightDiffBP <= 0 {
		p.NightDiffBP = d.NightDiffBP
	}
	if p.OvertimeBP <= 0 {
		p.OvertimeBP = d.OvertimeBP
	}
	if p.RestDayOvertimeBP <= 0 {
		p.RestDayOvertimeBP = d.RestDayOvertimeBP
	}
	if p.RestDayPremiumBP <= 0 {
		p.RestDayPremiumBP = d.RestDayPremiumBP
	}
	if p.SpecialDayBP <= 0 {
		p.SpecialDayBP = d.SpecialDayBP
	}
	if p.RegularHolidayBP <= 0 {
		p.RegularHolidayBP = d.RegularHolidayBP
	}
	return p
}

// Validate refuses settings that would produce nonsense. The ceilings are
// generous — a shop may pay far above the floor — but a rate typed as 10000
// when 1000 was meant is a hundredfold error on a payslip and is worth
// catching at the form.
func (p Policy) Validate() error {
	if _, err := LoadZone(p.HomeZone); err != nil {
		return err
	}
	for _, g := range []struct {
		name  string
		value int
	}{
		{"the late grace window", p.LateGraceMinutes},
		{"the early-logout grace window", p.EarlyLogoutGraceMinutes},
		{"the early-login window", p.EarlyLoginMinutes},
		{"the overtime grace window", p.OvertimeGraceMinutes},
	} {
		if g.value < 0 || g.value > 240 {
			return fmt.Errorf("%s runs from 0 to 240 minutes", g.name)
		}
	}
	if p.BackdateGraceMinutes < 0 || p.BackdateGraceMinutes > 30*MinutesPerDay {
		return fmt.Errorf("the back-dating grace window runs from 0 to thirty days")
	}
	if p.FutureGraceMinutes < 0 || p.FutureGraceMinutes > 60 {
		return fmt.Errorf("the allowance for a clock that is out runs from 0 to 60 minutes")
	}
	if p.AdherenceTargetBP < 0 || p.AdherenceTargetBP > 10000 {
		return fmt.Errorf("the adherence target runs from 0 to 100 per cent")
	}
	switch p.IntervalMinutes {
	case 5, 10, 15, 20, 30, 60:
	default:
		return fmt.Errorf("the reporting interval is 5, 10, 15, 20, 30 or 60 minutes")
	}
	if p.NormalDayMinutes < 60 || p.NormalDayMinutes > MinutesPerDay {
		return fmt.Errorf("the normal working day runs from one to twenty-four hours")
	}
	if p.NormalDayMinutes > NormalDayFloorMinutes {
		return fmt.Errorf("the normal working day cannot be longer than the eight hours set by article 83 of the Labor Code; overtime past eight hours is what article 87 prices")
	}
	if !p.NightWindow.Start.Valid() || !p.NightWindow.End.Valid() {
		return fmt.Errorf("the night window needs two times of day")
	}
	if p.NightWindow.Minutes() <= 0 || p.NightWindow.Minutes() > MinutesPerDay {
		return fmt.Errorf("the night window has to be a stretch of one day")
	}
	for _, r := range []struct {
		name  string
		value int
		floor int
	}{
		{"the night shift differential", p.NightDiffBP, NightDiffFloorBP},
		{"the overtime premium", p.OvertimeBP, OvertimeFloorBP},
		{"the rest-day overtime premium", p.RestDayOvertimeBP, RestDayOvertimeFloorBP},
		{"the rest-day premium", p.RestDayPremiumBP, RestDayPremiumFloorBP},
		{"the special-day premium", p.SpecialDayBP, RestDayPremiumFloorBP},
		{"the regular-holiday premium", p.RegularHolidayBP, RegularHolidayFloorBP},
	} {
		if r.value < 0 || r.value > 100000 {
			return fmt.Errorf("%s runs from 0 to 1000 per cent", r.name)
		}
		if r.value < r.floor {
			return fmt.Errorf("%s is %s, below the %s the Labor Code sets as the minimum",
				r.name, Percent(r.value), Percent(r.floor))
		}
	}
	// Nought is allowed for these two: it means the file predates them.
	for _, r := range []struct {
		name  string
		value int
		floor int
	}{
		{"the premium for a special day on a rest day", p.SpecialRestDayBP, SpecialRestDayFloorBP},
		{"the premium for a regular holiday on a rest day", p.HolidayRestDayBP, HolidayRestDayFloorBP},
	} {
		if r.value < 0 || r.value > 100000 {
			return fmt.Errorf("%s runs from 0 to 1000 per cent", r.name)
		}
		if r.value > 0 && r.value < r.floor {
			return fmt.Errorf("%s is %s, below the %s minimum", r.name, Percent(r.value), Percent(r.floor))
		}
	}
	return nil
}

// Percent renders basis points as a percentage: 1000 becomes "10%".
func Percent(bp int) string {
	whole, fraction := bp/100, bp%100
	switch {
	case fraction == 0:
		return fmt.Sprintf("%d%%", whole)
	case fraction%10 == 0:
		return fmt.Sprintf("%d.%d%%", whole, fraction/10)
	default:
		return fmt.Sprintf("%d.%02d%%", whole, fraction)
	}
}
