package cmd

import (
	"context"
	"io/fs"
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

// describePairError is what the pairing job hands to the page: a sentence, and
// the pieces the page translates it with. The keys have to survive that trip.
func TestDescribePairErrorCarriesTheLocaleKeys(t *testing.T) {
	info := describePairError(appleTVClassicPairLog, nil, true)

	if info.Key != "pair_err_missing_value" {
		t.Fatalf("Key=%q, want pair_err_missing_value", info.Key)
	}
	if info.Code != -12 || info.Name != "MissingValue" {
		t.Fatalf("Code=%d Name=%q, want -12 MissingValue", info.Code, info.Name)
	}
	if info.AdviceKey != pairErrAdviceCoreDeviceKey {
		t.Fatalf("AdviceKey=%q, want %q", info.AdviceKey, pairErrAdviceCoreDeviceKey)
	}
	if !strings.Contains(info.Text, "CoreDevice") {
		t.Fatalf("Text=%q does not carry the Russian advice", info.Text)
	}

	// A network phone pairing gets the same sentence without the Apple TV advice.
	if plain := describePairError(appleTVClassicPairLog, nil, false); plain.AdviceKey != "" {
		t.Fatalf("AdviceKey=%q on a non-wireless pairing", plain.AdviceKey)
	}

	// A code the table does not know stays raw, with no keys at all.
	unknown := describePairError("ERROR: Device X returned unhandled error code -99\n", nil, true)
	if unknown.Key != "" || unknown.Code != 0 || unknown.AdviceKey != "" {
		t.Fatalf("unknown code produced keys: %+v", unknown)
	}
	if !strings.Contains(unknown.Text, "-99") {
		t.Fatalf("Text=%q, want the raw tool line", unknown.Text)
	}
}

// Every key the pairing table uses must exist in every shipped language, and the
// Russian copy has to match the table - otherwise the page shows a bare key or
// two different wordings for the same failure.
func TestPairErrorKeysExistInEveryLocale(t *testing.T) {
	root, err := fs.Sub(embeddedAssets, "gui_assets")
	if err != nil {
		t.Fatalf("cannot open embedded assets: %v", err)
	}

	index := readLocaleIndex(t, root, "gui_assets", localesDirName)

	keys := map[string]bool{
		pairErrCodeDetailKey:       true,
		pairErrAdviceCoreDeviceKey: true,
	}
	for _, phrase := range lockdownErrorPhrases {
		keys[phrase.Key] = true
	}
	// The dialog's own sentences - statuses and the failures that are not a
	// device answer - are translated the same way.
	for key := range pairTexts {
		keys[key] = true
	}

	for _, code := range index.Languages {
		doc := readLocaleDocument(t, root, "gui_assets", localesDirName, code)
		for key := range keys {
			if _, ok := doc.Strings[key]; !ok {
				t.Errorf("locale %q is missing key %q", code, key)
			}
		}
	}

	ru := readLocaleDocument(t, root, "gui_assets", localesDirName, "ru")
	for code, phrase := range lockdownErrorPhrases {
		if got := ru.Strings[phrase.Key]; got != phrase.Text {
			t.Errorf("code %d: ru.json says %q, the table says %q", code, got, phrase.Text)
		}
	}
	for key, text := range pairTexts {
		if got := ru.Strings[key]; got != text {
			t.Errorf("%s: ru.json says %q, the table says %q", key, got, text)
		}
	}

	for _, placeholder := range []string{"{code}", "{name}"} {
		if !strings.Contains(ru.Strings[pairErrCodeDetailKey], placeholder) {
			t.Errorf("%s lost %s", pairErrCodeDetailKey, placeholder)
		}
	}
}
