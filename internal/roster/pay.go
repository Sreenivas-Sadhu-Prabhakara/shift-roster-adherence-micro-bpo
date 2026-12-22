package roster

import (
	"fmt"
	"strconv"
	"strings"
)

// Centavos is money as a whole number of centavos.
//
// Wages are never held in this tool as a decimal fraction. A peso amount in a
// binary float does not survive being added up four hundred times, and the
// result of that arithmetic is somebody's payslip.
type Centavos int64

// MaxRateCentavos caps an hourly or daily rate at ten million pesos. It is far
// above any real figure; it is there so the multiplications below cannot
// overflow and so a rate typed in pesos where centavos were meant is caught.
const MaxRateCentavos = Centavos(1_000_000_00)

// String renders centavos as pesos and centavos, without a currency symbol so
// the caller can put one where it belongs.
func (c Centavos) String() string {
	sign := ""
	v := int64(c)
	if v < 0 {
		sign, v = "-", -v
	}
	whole, fraction := v/100, v%100
	// Group the pesos in threes, which is how an amount is read aloud.
	digits := strconv.FormatInt(whole, 10)
	var grouped strings.Builder
	for i, ch := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(ch)
	}
	return fmt.Sprintf("%s%s.%02d", sign, grouped.String(), fraction)
}

// ParseCentavos reads an amount typed as pesos, with or without a decimal
// point, commas or a peso sign. It refuses anything with more than two decimal
// places rather than rounding it silently.
func ParseCentavos(raw string) (Centavos, error) {
	cleaned := strings.NewReplacer(",", "", " ", "", "₱", "", "P", "", "p", "").Replace(strings.TrimSpace(raw))
	if cleaned == "" {
		return 0, nil
	}
	negative := strings.HasPrefix(cleaned, "-")
	cleaned = strings.TrimPrefix(cleaned, "-")

	pesos, centavos := cleaned, "00"
	if dot := strings.IndexByte(cleaned, '.'); dot >= 0 {
		pesos, centavos = cleaned[:dot], cleaned[dot+1:]
		if pesos == "" {
			pesos = "0"
		}
		switch len(centavos) {
		case 0:
			centavos = "00"
		case 1:
			centavos += "0"
		case 2:
		default:
			return 0, fmt.Errorf("%q has more than two decimal places; money here is pesos and centavos", raw)
		}
	}
	whole, err := strconv.ParseInt(pesos, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	part, err := strconv.ParseInt(centavos, 10, 64)
	if err != nil || part < 0 || part > 99 {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	total := Centavos(whole*100 + part)
	if negative {
		total = -total
	}
	return total, nil
}

// RateBasis is the period a wage rate is quoted for.
type RateBasis string

const (
	// Hourly is a rate per hour.
	Hourly RateBasis = "hourly"
	// Daily is a rate per working day, divided by the normal working day to
	// price an hour. The Labor Code's eight hours is the default divisor and
	// is a setting.
	Daily RateBasis = "daily"
)

// ParseRateBasis reads the basis from a form field.
func ParseRateBasis(raw string) (RateBasis, error) {
	switch b := RateBasis(strings.ToLower(strings.TrimSpace(raw))); b {
	case Hourly, Daily:
		return b, nil
	case "":
		return Daily, nil
	}
	return "", fmt.Errorf("%q is not a wage basis: use hourly or daily", raw)
}

// Rate is a wage: an amount and the period it is quoted for.
//
// Only hourly and daily are offered. A monthly salary needs a divisor that
// varies by employer — the number of paid days assumed in a month — and this
// tool will not guess it. Work out your own daily equivalent and enter that;
// the tool would otherwise be inventing a figure that lands on a payslip.
type Rate struct {
	Basis  RateBasis `json:"basis"`
	Amount Centavos  `json:"amount"`
}

// Validate refuses a rate the arithmetic cannot safely use.
func (r Rate) Validate() error {
	if _, err := ParseRateBasis(string(r.Basis)); err != nil {
		return err
	}
	if r.Amount < 0 {
		return fmt.Errorf("a wage rate cannot be negative")
	}
	if r.Amount > MaxRateCentavos {
		return fmt.Errorf("a wage rate of %s is beyond what this tool will calculate with", r.Amount)
	}
	return nil
}

// Set reports whether a rate was entered at all. A shift for an agent with no
// rate on file still produces every minute figure; only the peso columns are
// left blank, which is better than printing a zero somebody might believe.
func (r Rate) Set() bool { return r.Amount > 0 }

// minutesDivisor is how many minutes of work the quoted amount buys.
func (r Rate) minutesDivisor(normalDayMinutes int) int64 {
	if r.Basis == Hourly {
		return 60
	}
	if normalDayMinutes <= 0 {
		normalDayMinutes = NormalDayFloorMinutes
	}
	return int64(normalDayMinutes)
}

// Pay prices a number of minutes at a multiple of the rate, given in basis
// points: 10000 is the plain rate, 12500 is the rate plus twenty-five per cent,
// 1000 is a ten per cent differential on its own.
//
// It divides once, at the end, with half-up rounding. Deriving an hourly rate
// from a daily one first and then multiplying would round twice and leave the
// total a centavo or two adrift of the sum of its lines.
func (r Rate) Pay(minutes, bp, normalDayMinutes int) Centavos {
	if minutes <= 0 || bp <= 0 || r.Amount <= 0 {
		return 0
	}
	numerator := int64(r.Amount) * int64(minutes) * int64(bp)
	denominator := r.minutesDivisor(normalDayMinutes) * 10000
	// Half-up, in integers.
	return Centavos((numerator*2 + denominator) / (denominator * 2))
}

// HourlyCentavos is the rate per hour, shown in the interface so the person
// entering a daily rate can see what it comes to. It rounds, so it is for
// display only; Pay never uses it.
func (r Rate) HourlyCentavos(normalDayMinutes int) Centavos {
	return r.Pay(60, 10000, normalDayMinutes)
}

// PayLine is one priced component of a shift, carrying the rule it comes from
// so the figure can be argued with.
type PayLine struct {
	Label   string   `json:"label"`
	Basis   string   `json:"basis"`
	Minutes int      `json:"minutes"`
	RateBP  int      `json:"rateBp"`
	Amount  Centavos `json:"amount"`
	// Priced is false when the agent has no wage rate on file: the minutes are
	// still counted and the amount is left out rather than shown as nought.
	Priced bool `json:"priced"`
}

// ShiftPay is what one shift's actual worked minutes come to.
//
// The minute counts are the product here and they are exact. The peso amounts
// are an indicative calculation at the rates in the settings, meant to be
// handed to whoever runs payroll and checked against the employer's own
// arrangement — not a payroll run.
type ShiftPay struct {
	ShiftID  string `json:"shiftId"`
	AgentID  string `json:"agentId"`
	ClientID string `json:"clientId"`
	Date     Date   `json:"date"`

	// DayKind is what the roster says the day was: ordinary, rest day,
	// special day or regular holiday, or one of the last two on a rest day.
	DayKind string `json:"dayKind"`

	// OutOfDate is true when a holiday or special day fell on the rest day and
	// the settings have no rate for that yet, so the amount is too low.
	OutOfDate bool `json:"outOfDate"`

	PayableMinutes  int `json:"payableMinutes"`
	OrdinaryMinutes int `json:"ordinaryMinutes"`
	OvertimeMinutes int `json:"overtimeMinutes"`

	// NightMinutes is every payable minute inside the night window; the two
	// below split it across ordinary and overtime hours, because the
	// differential is a percentage of whichever rate those hours are paid at.
	NightMinutes         int `json:"nightMinutes"`
	NightOrdinaryMinutes int `json:"nightOrdinaryMinutes"`
	NightOvertimeMinutes int `json:"nightOvertimeMinutes"`

	// Night is the night minutes as intervals, so the interface can show which
	// part of the shift earned the differential.
	Night Intervals `json:"night"`

	Lines  []PayLine `json:"lines"`
	Total  Centavos  `json:"total"`
	Priced bool      `json:"priced"`
}

// lastMinutes takes the final n minutes of a set of intervals, walking from the
// end. Overtime is the time worked past the normal day, and "past" means last
// in the day, not last in the list.
func lastMinutes(s Intervals, n int) Intervals {
	if n <= 0 {
		return Intervals{}
	}
	normalised := s.Normalise()
	out := Intervals{}
	remaining := n
	for i := len(normalised) - 1; i >= 0 && remaining > 0; i-- {
		span := normalised[i].Span()
		if span <= remaining {
			out = append(out, normalised[i])
			remaining -= span
			continue
		}
		out = append(out, Interval{From: normalised[i].To - Minute(remaining), To: normalised[i].To})
		remaining = 0
	}
	return out.Normalise()
}

// PriceShift turns one measured shift into pay lines.
//
// The order of operations matters and follows the Labor Code's own: the hours
// are first priced at the rate the day attracts — ordinary, rest day, special
// day or regular holiday — then the hours past the normal day are paid at that
// rate plus the overtime premium, and the night shift differential is a
// percentage of whichever of those rates the night minutes were paid at.
func PriceShift(a Adherence, shift Shift, rate Rate, policy Policy) (ShiftPay, error) {
	policy = policy.Normalise()
	home, err := LoadZone(policy.HomeZone)
	if err != nil {
		return ShiftPay{}, err
	}

	out := ShiftPay{
		ShiftID:  a.ShiftID,
		AgentID:  a.AgentID,
		ClientID: a.ClientID,
		Date:     a.Date,
		Lines:    []PayLine{},
		Priced:   rate.Set(),
	}

	payable := a.Payable.Normalise()
	out.PayableMinutes = payable.Total()
	if out.PayableMinutes == 0 {
		out.DayKind = dayKind(shift)
		return out, nil
	}

	// Which minutes are overtime: the ones past the normal working day, taken
	// from the end of the day's work.
	overtimeMinutes := out.PayableMinutes - policy.NormalDayMinutes
	if overtimeMinutes < 0 {
		overtimeMinutes = 0
	}
	overtime := lastMinutes(payable, overtimeMinutes)
	ordinary := payable.Subtract(overtime)
	out.OvertimeMinutes = overtime.Total()
	out.OrdinaryMinutes = ordinary.Total()

	// The night window is measured where the agent is, not where the client
	// is. Article 86 is about working at night, and the night in question is
	// the one outside the agent's window.
	night := policy.NightWindow.Occurrences(payable.Bounds(), home)
	out.Night = payable.Intersect(night)
	out.NightMinutes = out.Night.Total()
	out.NightOrdinaryMinutes = ordinary.Intersect(night).Total()
	out.NightOvertimeMinutes = overtime.Intersect(night).Total()

	dayBP, dayLabel, dayBasis := dayFactor(shift, policy)
	out.DayKind = dayKind(shift)
	out.OutOfDate = shift.RestDay &&
		(shift.Holiday == SpecialDay && policy.SpecialRestDayBP <= 0 ||
			shift.Holiday == RegularHoliday && policy.HolidayRestDayBP <= 0)

	add := func(label, basis string, minutes, bp int) {
		if minutes <= 0 {
			return
		}
		line := PayLine{Label: label, Basis: basis, Minutes: minutes, RateBP: bp, Priced: rate.Set()}
		line.Amount = rate.Pay(minutes, bp, policy.NormalDayMinutes)
		out.Total += line.Amount
		out.Lines = append(out.Lines, line)
	}

	add(dayLabel, dayBasis, out.OrdinaryMinutes, dayBP)

	// Overtime on a rest day or a holiday is the premium on top of that day's
	// own rate, not on top of the plain rate.
	overtimePremium := policy.OvertimeBP
	overtimeBasis := "Labor Code, art. 87 — work beyond eight hours a day, plus at least 25%"
	if shift.RestDay || shift.Holiday != NotHoliday {
		overtimePremium = policy.RestDayOvertimeBP
		overtimeBasis = "Labor Code, art. 87 — overtime on a rest day or holiday, plus at least 30% of that day's rate"
	}
	overtimeBP := compound(dayBP, 10000+overtimePremium)
	add("Overtime", overtimeBasis, out.OvertimeMinutes, overtimeBP)

	nightBasis := fmt.Sprintf("Labor Code, art. 86 — not less than 10%% of the regular wage for each hour between %s and %s",
		policy.NightWindow.Start, policy.NightWindow.End)
	add("Night shift differential", nightBasis, out.NightOrdinaryMinutes, compound(dayBP, policy.NightDiffBP))
	add("Night shift differential on overtime", nightBasis, out.NightOvertimeMinutes, compound(overtimeBP, policy.NightDiffBP))

	return out, nil
}

// compound applies one basis-point factor to another: 13000 and 13000 give
// 16900, which is a rest-day rate with rest-day overtime on top of it.
func compound(a, b int) int {
	return int((int64(a)*int64(b)*2 + 10000) / 20000)
}

func dayKind(s Shift) string {
	switch {
	case s.Holiday == RegularHoliday && s.RestDay:
		return "regular holiday falling on a rest day"
	case s.Holiday == RegularHoliday:
		return "regular holiday"
	case s.Holiday == SpecialDay && s.RestDay:
		return "special day falling on a rest day"
	case s.Holiday == SpecialDay:
		return "special (non-working) day"
	case s.RestDay:
		return "rest day"
	default:
		return "ordinary day"
	}
}

// dayFactor is what the first eight hours of the day are paid at, as a
// multiple of the plain rate in basis points, with the rule it comes from.
//
// A special day on the rest day has a premium of its own, at least 50% under
// article 93(c); a shop whose premium for either day alone is higher keeps the
// higher one. A regular holiday on the rest day adds at least 30% of the
// holiday rate. Where the settings have no figure for these yet, the day is
// priced as this tool always priced it and ShiftPay.OutOfDate says so.
func dayFactor(s Shift, policy Policy) (bp int, label, basis string) {
	switch {
	case s.Holiday == RegularHoliday && s.RestDay && policy.HolidayRestDayBP > 0:
		return compound(10000+policy.RegularHolidayBP, 10000+policy.HolidayRestDayBP), "Regular holiday on a rest day",
			"Labor Code, art. 94, and DOLE's holiday pay rules — twice the regular rate, plus at least 30% of that on the scheduled rest day"
	case s.Holiday == RegularHoliday:
		return 10000 + policy.RegularHolidayBP, "Regular holiday hours",
			"Labor Code, art. 94 — work on a regular holiday is paid twice the regular rate"
	case s.Holiday == SpecialDay:
		if s.RestDay {
			return 10000 + max(policy.SpecialDayBP, policy.RestDayPremiumBP, policy.SpecialRestDayBP), "Special day on a rest day",
				"Labor Code, art. 93(c) — work on a special day that is also the scheduled rest day, plus at least 50%"
		}
		return 10000 + policy.SpecialDayBP, "Special-day hours",
			"Labor Code, art. 93 — work on a special day, plus at least 30%"
	case s.RestDay:
		return 10000 + policy.RestDayPremiumBP, "Rest-day hours",
			"Labor Code, art. 93 — work on a scheduled rest day, plus at least 30%"
	default:
		return 10000, "Ordinary hours", "Labor Code, art. 83 — normal hours of work, not exceeding eight a day"
	}
}

// PayTotals adds up many shifts' pay for a payroll period.
type PayTotals struct {
	Shifts               int      `json:"shifts"`
	PayableMinutes       int      `json:"payableMinutes"`
	OrdinaryMinutes      int      `json:"ordinaryMinutes"`
	OvertimeMinutes      int      `json:"overtimeMinutes"`
	NightMinutes         int      `json:"nightMinutes"`
	NightOvertimeMinutes int      `json:"nightOvertimeMinutes"`
	Total                Centavos `json:"total"`
	// Unpriced counts shifts whose agent has no wage rate on file, so a total
	// that is missing somebody is never passed off as complete.
	Unpriced int `json:"unpriced"`
	// OutOfDate counts shifts priced without the rest-day rate they are owed.
	OutOfDate int `json:"outOfDate"`
}

// TotalPay adds up priced shifts.
func TotalPay(rows []ShiftPay) PayTotals {
	out := PayTotals{}
	for _, r := range rows {
		out.Shifts++
		out.PayableMinutes += r.PayableMinutes
		out.OrdinaryMinutes += r.OrdinaryMinutes
		out.OvertimeMinutes += r.OvertimeMinutes
		out.NightMinutes += r.NightMinutes
		out.NightOvertimeMinutes += r.NightOvertimeMinutes
		out.Total += r.Total
		if !r.Priced && r.PayableMinutes > 0 {
			out.Unpriced++
		}
		if r.OutOfDate {
			out.OutOfDate++
		}
	}
	return out
}
