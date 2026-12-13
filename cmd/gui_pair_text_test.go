package cmd

import (
	"errors"
	"strings"
	"testing"
)

// Every status the dialog shows travels with its locale key, and the Russian
// sentence stays behind as the fallback for anything reading the API.
func TestPairJobMessagesCarryTheirKey(t *testing.T) {
	job := &pairJob{ID: "pair_test_texts", Status: "pairing"}

	job.setMessage(pairMsgWaitingDeviceKey)
	if job.MessageKey != pairMsgWaitingDeviceKey || job.Message != "Ожидание устройства…" {
		t.Fatalf("setMessage left %q / %q", job.MessageKey, job.Message)
	}

	job.setMessage(pairMsgSuccessKey)
	if job.MessageKey != pairMsgSuccessKey || job.Message != "Сопряжение выполнено" {
		t.Fatalf("setMessage left %q / %q", job.MessageKey, job.Message)
	}
}

// A failure that is not a device answer carries a key and no code, and the
// nested message goes where the locale string asks for it.
func TestPairJobErrorsCarryTheirKey(t *testing.T) {
	job := &pairJob{ID: "pair_test_texts_err", Status: "error", ErrorCode: -12, ErrorName: "MissingValue"}

	job.setError(pairErrConsoleClosedKey, "exit status 1")

	if job.ErrorKey != pairErrConsoleClosedKey {
		t.Fatalf("ErrorKey=%q", job.ErrorKey)
	}
	if job.ErrorParam != "exit status 1" {
		t.Fatalf("ErrorParam=%q", job.ErrorParam)
	}
	if !strings.Contains(job.Error, "exit status 1") {
		t.Fatalf("Error=%q does not carry the nested message", job.Error)
	}
	// The code of an earlier failure must not survive: the page would print
	// "(код -12, MissingValue)" after a sentence about a console window.
	if job.ErrorCode != 0 || job.ErrorName != "" || job.ErrorAdviceKey != "" {
		t.Fatalf("stale code fields: %d %q %q", job.ErrorCode, job.ErrorName, job.ErrorAdviceKey)
	}

	job.setError(pairErrTimeoutKey, "")
	if job.ErrorParam != "" || job.Error != "Истекло время ожидания сопряжения" {
		t.Fatalf("timeout left %q / %q", job.ErrorParam, job.Error)
	}
}

func TestPairJobClearErrorDropsTheKeys(t *testing.T) {
	job := &pairJob{ID: "pair_test_clear", Status: "error"}
	job.setError(pairErrTimeoutKey, "")

	job.clearError()

	if job.Error != "" || job.ErrorKey != "" || job.ErrorCode != 0 || job.ErrorParam != "" {
		t.Fatalf("clearError left %+v", job)
	}
}

// A PIN that arrives after the job is gone names the sentence to show, instead
// of a bare English error in the middle of a translated dialog.
func TestWritePinErrorsCarryLocaleKeys(t *testing.T) {
	if err := pairJobs.writePin("pair_test_missing", "1234"); err == nil {
		t.Fatal("expected an error for an unknown job")
	} else {
		var pinErr pairPinError
		if !errors.As(err, &pinErr) {
			t.Fatalf("error %T does not carry a locale key", err)
		}
		if pinErr.Key != pairErrNoJobKey {
			t.Fatalf("Key=%q, want %q", pinErr.Key, pairErrNoJobKey)
		}
	}

	job := &pairJob{ID: "pair_test_pin_done", Status: "completed"}
	pairJobs.add(job)
	defer pairJobs.deleteJob(job.ID)

	err := pairJobs.writePin(job.ID, "1234")
	var pinErr pairPinError
	if !errors.As(err, &pinErr) || pinErr.Key != pairErrNoPINInputKey {
		t.Fatalf("writePin on a finished job=%v", err)
	}
}

// The device-free fallback keeps a key as well, so "pairing failed" is not the
// only sentence that stays Russian.
func TestDescribePairErrorFallsBackToAKeyedSentence(t *testing.T) {
	info := describePairError("", nil, false)

	if info.Key != pairErrFailedKey {
		t.Fatalf("Key=%q, want %q", info.Key, pairErrFailedKey)
	}
	if info.Code != 0 || info.AdviceKey != "" {
		t.Fatalf("a keyed fallback must not carry a code: %+v", info)
	}
	if info.Text != pairTexts[pairErrFailedKey] {
		t.Fatalf("Text=%q", info.Text)
	}
}
