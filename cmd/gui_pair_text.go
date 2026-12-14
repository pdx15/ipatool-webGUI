package cmd

import "strings"

// The pairing dialog shows more than the device's error codes: the job has
// statuses of its own ("waiting for the device", "pairing done") and the HTTP
// layer has answers for a PIN that arrives too late. Each of them is written
// here as the Russian sentence the API keeps, and as the locale key the page
// translates it with.
const (
	pairMsgWaitingDeviceKey = "pair_msg_waiting_device"
	pairMsgEnterPINKey      = "pair_msg_enter_pin"
	pairMsgPINSentKey       = "pair_msg_pin_sent"
	pairMsgSuccessKey       = "pair_msg_success"
	pairMsgCancelledKey     = "pair_msg_cancelled"
	pairMsgConsolePINKey    = "pair_msg_console_pin"
	pairMsgEnterCodeTVKey   = "pair_msg_enter_code_tv"

	pairErrTimeoutKey               = "pair_err_timeout"
	pairErrConsoleClosedKey         = "pair_err_console_closed"
	pairErrFailedKey                = "pair_err_failed"
	pairErrManualConsoleKey         = "pair_err_manual_console"
	pairErrCoreDevicePairingModeKey = "pair_err_coredevice_pairing_mode"
	pairErrCoreDeviceNotPairedKey   = "pair_err_coredevice_not_paired"
	pairErrNoJobKey                 = "pair_err_no_job"
	pairErrNoPINInputKey            = "pair_err_no_pin_input"
	pairErrPINSendKey               = "pair_err_pin_send"

	// pairErrParamPlaceholder is where a failure that carries a nested message
	// (a tool that exited, a PIN that could not be written) puts it.
	pairErrParamPlaceholder = "{error}"
)

// pairTexts holds the Russian copy for every key above. The `pair_err_` keys
// double as fallbacks in the locale-aware error path, so the wording here and in
// locales/ru.json has to stay identical - the locale test checks that.
var pairTexts = map[string]string{
	pairMsgWaitingDeviceKey: "Ожидание устройства…",
	pairMsgEnterPINKey:      "Введите PIN, показанный на устройстве",
	pairMsgPINSentKey:       "PIN отправлен, ожидание ответа устройства…",
	pairMsgSuccessKey:       "Сопряжение выполнено",
	pairMsgCancelledKey:     "Сопряжение отменено",
	pairMsgConsolePINKey:    "Введите PIN с экрана Apple TV в открывшемся окне консоли",
	pairMsgEnterCodeTVKey:   "Введите код, показанный на Apple TV",

	pairErrTimeoutKey:               "Истекло время ожидания сопряжения",
	pairErrConsoleClosedKey:         "Окно idevicepair закрылось: {error}. Если PIN не подошёл, запустите сопряжение ещё раз.",
	pairErrFailedKey:                "Сопряжение не удалось",
	pairErrManualConsoleKey:         "На Windows PIN читается с клавиатуры консоли, поэтому сопряжение Apple TV запускается вручную.",
	pairErrCoreDevicePairingModeKey: "Включите на Apple TV режим сопряжения: «Настройки → Пульты и устройства → Remote App and Devices»",
	pairErrCoreDeviceNotPairedKey:   "CoreDevice принял команду, но приставка осталась недоступной. Откройте на Apple TV «Настройки → Пульты и устройства → Remote App and Devices» и повторите сопряжение.",
	pairErrNoJobKey:                 "Задание сопряжения не найдено — запустите сопряжение заново",
	pairErrNoPINInputKey:            "Сопряжение уже не ждёт PIN",
	pairErrPINSendKey:               "Не удалось передать PIN: {error}",
}

// pairText returns the Russian copy for a key, with {error} filled in when the
// failure has a nested message.
func pairText(key, param string) string {
	text := pairTexts[key]
	if param == "" {
		return text
	}

	return strings.ReplaceAll(text, pairErrParamPlaceholder, param)
}

// setMessage stores a status the page translates, keeping the Russian sentence
// as the fallback for anything reading the JSON API on its own.
func (j *pairJob) setMessage(key string) {
	j.MessageKey = key
	j.Message = pairText(key, "")
}

// setError stores a failure that is not a device answer. It carries no code and
// no protocol name: the page shows the sentence as it is.
func (j *pairJob) setError(key, param string) {
	j.ErrorKey = key
	j.ErrorParam = param
	j.Error = pairText(key, param)
	j.ErrorCode = 0
	j.ErrorName = ""
	j.ErrorAdviceKey = ""
}

// pairPinError is a PIN that could not be delivered. It names the sentence the
// page shows, so the dialog does not fall back to a Russian line in a German
// interface.
type pairPinError struct {
	Key   string
	Param string
	Text  string
}

func (e pairPinError) Error() string {
	return e.Text
}

func newPairPinError(key, param string) pairPinError {
	return pairPinError{Key: key, Param: param, Text: pairText(key, param)}
}

// clearError drops whatever an earlier attempt left behind: a job that ends well
// must not keep the key of an older failure.
func (j *pairJob) clearError() {
	j.Error = ""
	j.ErrorKey = ""
	j.ErrorCode = 0
	j.ErrorName = ""
	j.ErrorAdviceKey = ""
	j.ErrorParam = ""
}
