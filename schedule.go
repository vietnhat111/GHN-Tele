package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- giờ / ca

// parseHHMM: "HH:MM" → số phút trong ngày.
func parseHHMM(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, false
	}
	hh, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	mm, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// có hàng trong xe = có ít nhất 1 kiện
func hasCargo(it Transport) bool {
	return totalPkg(it.WillDropOff) != 0
}

func hhmmToMin(s string) int {
	if m, ok := parseHHMM(s); ok {
		return m
	}
	return -1
}

func inSpan(nowMin, start, end int) bool {
	if start == end {
		return true
	}
	if start < end {
		return nowMin >= start && nowMin < end
	}
	return nowMin >= start || nowMin < end
}

func inWatchWindow(now time.Time, cfg Config) bool {
	from := hhmmToMin(cfg.watchFrom())
	to := hhmmToMin(cfg.watchTo())
	if from < 0 || to < 0 {
		return true
	}
	return inSpan(now.Hour()*60+now.Minute(), from, to)
}

// ---------------------------------------------------------------- ca

type Shift struct {
	Name  string
	Start int
	End   int
}

func parseShifts(s string) []Shift {
	var out []Shift
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		segs := strings.SplitN(p, "-", 2)
		if len(segs) != 2 {
			continue
		}
		st, ok1 := parseHHMM(segs[0])
		en, ok2 := parseHHMM(segs[1])
		if !ok1 || !ok2 {
			continue
		}
		out = append(out, Shift{
			Name:  fmt.Sprintf("%02d:%02d-%02d:%02d", st/60, st%60, en/60, en%60),
			Start: st,
			End:   en,
		})
	}
	return out
}

func currentShift(now time.Time, cfg Config) (Shift, bool) {
	nm := now.Hour()*60 + now.Minute()
	var best *Shift
	bestLen := -1
	shifts := parseShifts(cfg.shiftsRaw())
	for i := range shifts {
		sh := shifts[i]
		if !inSpan(nm, sh.Start, sh.End) {
			continue
		}
		length := sh.End - sh.Start
		if length < 0 {
			length += 24 * 60
		}
		if length > bestLen {
			bestLen = length
			best = &shifts[i]
		}
	}
	if best == nil {
		return Shift{}, false
	}
	return *best, true
}
