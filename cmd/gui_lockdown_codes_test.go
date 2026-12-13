package cmd

import (
	"context"
	"strings"
	"testing"
)

// appleTVClassicPairLog is the tail of a real idevicepair -w pair run against an
// Apple TV "Гостиная" (AppleTV18,1, tvOS 27.3): the PIN was accepted, the device
// sent its keys back, and then the tool printed a code it has no message for.
const appleTVClassicPairLog = `Pairing
Enter PIN: ******
altIRK: SJQg2/CmEgNsQeOHgbvDkg==
btAddr: 64:c0:45:10:0f:75
accountID: 29366C69-AE59-4B83-8536-BD13C74A0FA4
model: AppleTV18,1
wifiMAC: ZMBFAgRo
udid: 00008150-001405441EF8401C
name: Гостиная
ERROR: Device fff64:c0:45:02:04:68fff returned unhandled error code -12
`

func TestSummarizePairErrorNamesTheCodeTheToolLeavesBare(t *testing.T) {
	got := summarizePairError(appleTVClassicPairLog, context.DeadlineExceeded)

	for _, want := range []string{"не прислало ожидаемое значение", "код -12", "MissingValue"} {
		if !strings.Contains(got, want) {
			t.Fatalf("summarizePairError=%q does not mention %q", got, want)
		}
	}

	if strings.Contains(got, "unhandled error code") {
		t.Fatalf("summarizePairError still shows the raw tool line: %q", got)
	}
}

func TestSummarizePairErrorPointsAnAppleTVAtTheWorkingRoute(t *testing.T) {
	wireless := summarizePairErrorFor(appleTVClassicPairLog, context.DeadlineExceeded, true)
	if !strings.Contains(wireless, "CoreDevice") {
		t.Fatalf("wireless pairing error=%q does not name CoreDevice", wireless)
	}

	// The same code on a network phone pairing says nothing about Apple TV.
	wired := summarizePairErrorFor(appleTVClassicPairLog, context.DeadlineExceeded, false)
	if strings.Contains(wired, "CoreDevice") {
		t.Fatalf("non-wireless pairing error=%q should not mention CoreDevice", wired)
	}
}

func TestSummarizePairErrorKeepsCodesItDoesNotKnow(t *testing.T) {
	log := "ERROR: Device 00008150-001405441EF8401C returned unhandled error code -99\n"

	if got := summarizePairError(log, nil); !strings.Contains(got, "-99") || !strings.Contains(got, "unhandled error code") {
		t.Fatalf("summarizePairError=%q, want the raw tool line", got)
	}
}

func TestSummarizePairErrorLeavesTheToolOwnMessagesAlone(t *testing.T) {
	log := "ERROR: Pairing is not possible over this connection.\n"

	if got := summarizePairError(log, context.DeadlineExceeded); got != "ERROR: Pairing is not possible over this connection." {
		t.Fatalf("summarizePairError=%q, want the tool sentence untouched", got)
	}
}

func TestPairErrorNumberReadsTheNumberOnly(t *testing.T) {
	tests := []struct {
		line string
		code int
		ok   bool
	}{
		{"ERROR: Device fff64:c0:45:02:04:68fff returned unhandled error code -12", -12, true},
		{"ERROR: Device X returned unhandled error code -256.", -256, true},
		{"ERROR: Device X returned unhandled error code", 0, false},
		{"ERROR: Device X returned unhandled error code nope", 0, false},
		{"ERROR: Pairing is not possible over this connection.", 0, false},
	}

	for _, test := range tests {
		code, ok := pairErrorNumber(test.line)
		if code != test.code || ok != test.ok {
			t.Fatalf("pairErrorNumber(%q)=(%d,%v), want (%d,%v)", test.line, code, ok, test.code, test.ok)
		}
	}
}

func TestDescribeLockdownErrorCoversTheProtocolTable(t *testing.T) {
	for _, code := range []int{-4, -8, -12, -17, -18, -29, -37, -256} {
		if text := describeLockdownError(code, false); text == "" {
			t.Fatalf("code %d has no sentence", code)
		}
	}

	if text := describeLockdownError(-9999, true); text != "" {
		t.Fatalf("unknown code produced %q", text)
	}

	// -12 is the code the classic Apple TV dialog stops on; the number, the
	// protocol name and the sentence all have to be there for a bug report.
	text := describeLockdownError(-12, false)
	for _, want := range []string{"-12", "MissingValue"} {
		if !strings.Contains(text, want) {
			t.Fatalf("describeLockdownError(-12)=%q does not mention %q", text, want)
		}
	}
}
