package cmd

import (
	"fmt"
	"strconv"
	"strings"
)

// idevicepair has a message for five answers from lockdownd and prints the rest
// as "ERROR: Device … returned unhandled error code -12" (print_error_message in
// tools/idevicepair.c). The numbers are the LOCKDOWN_E_* values from
// include/libimobiledevice/lockdown.h, so the list below is what the tool itself
// leaves out: the name of the failure and what it means for the person reading it.
//
// The one that showed up on an Apple TV in the classic "Remote App and Devices"
// mode is -12: the PIN was accepted, the device sent its keys back, and the
// answer did not carry a value the library expected.
type lockdownErrorPhrase struct {
	// Name is the protocol name behind the number, kept for bug reports.
	Name string
	// Key is the locale key the browser translates the sentence with.
	Key string
	// Text is the Russian sentence, used when the page has no such key yet and
	// by anything reading the JSON API on its own.
	Text string
}

// The locale keys a pairing failure needs besides the per-code sentences: the
// parenthetical that carries the number, and the sentence that points an Apple
// TV at the route that works.
const (
	pairErrCodeDetailKey       = "pair_err_code_detail"
	pairErrAdviceCoreDeviceKey = "pair_err_advice_coredevice"
)

// The sentences are stored without a closing full stop: the parenthetical with
// the code ends the sentence, and in Chinese and Japanese it ends with its own
// punctuation.
var lockdownErrorPhrases = map[int]lockdownErrorPhrase{
	-1:   {"InvalidArgument", "pair_err_invalid_argument", "Инструмент обратился к устройству с неверными данными — это ошибка программы, а не устройства"},
	-2:   {"InvalidConf", "pair_err_invalid_conf", "Устройство не знает этот компьютер: сопряжение нужно начать заново"},
	-3:   {"PlistError", "pair_err_plist_error", "Устройство ответило в неизвестном формате"},
	-4:   {"PairingFailed", "pair_err_pairing_failed", "Устройство отклонило сопряжение"},
	-5:   {"SslError", "pair_err_ssl_error", "Не удалось установить защищённое соединение с устройством"},
	-6:   {"DictError", "pair_err_dict_error", "Устройство ответило не тем, что ожидал инструмент"},
	-7:   {"ReceiveTimeout", "pair_err_receive_timeout", "Устройство не ответило вовремя"},
	-8:   {"MuxError", "pair_err_mux_error", "Нет связи со службой устройств (usbmuxd): проверьте, что она запущена"},
	-10:  {"InvalidResponse", "pair_err_invalid_response", "Устройство ответило неожиданно — протокол не совпал"},
	-11:  {"MissingKey", "pair_err_missing_key", "Устройство не прислало ключ, без которого сопряжение не продолжить"},
	-12:  {"MissingValue", "pair_err_missing_value", "Устройство не прислало ожидаемое значение на последнем шаге сопряжения"},
	-13:  {"GetProhibited", "pair_err_get_prohibited", "Устройство запрещает читать эти данные по этому соединению"},
	-14:  {"SetProhibited", "pair_err_set_prohibited", "Устройство запрещает менять эти данные по этому соединению"},
	-15:  {"RemoveProhibited", "pair_err_remove_prohibited", "Устройство запрещает удалять эти данные по этому соединению"},
	-16:  {"ImmutableValue", "pair_err_immutable_value", "Устройство не разрешает менять это значение"},
	-17:  {"PasswordProtected", "pair_err_password_protected", "Устройство защищено код-паролем: разблокируйте его и повторите"},
	-18:  {"UserDeniedPairing", "pair_err_user_denied_pairing", "На устройстве отказались от сопряжения"},
	-19:  {"PairingDialogResponsePending", "pair_err_pairing_dialog_pending", "На устройстве не подтвердили запрос на сопряжение"},
	-20:  {"MissingHostID", "pair_err_missing_host_id", "Устройство не знает этот компьютер"},
	-21:  {"InvalidHostID", "pair_err_invalid_host_id", "Устройство не знает этот компьютер: сопряжение нужно начать заново"},
	-22:  {"SessionActive", "pair_err_session_active", "С устройством уже открыт сеанс — закройте его и повторите"},
	-23:  {"SessionInactive", "pair_err_session_inactive", "Сеанс с устройством уже закрыт"},
	-24:  {"MissingSessionID", "pair_err_missing_session_id", "Инструмент не передал идентификатор сеанса — это ошибка программы"},
	-25:  {"InvalidSessionID", "pair_err_invalid_session_id", "Устройство не признало сеанс"},
	-26:  {"MissingService", "pair_err_missing_service", "Инструмент не указал службу устройства — это ошибка программы"},
	-27:  {"InvalidService", "pair_err_invalid_service", "Устройство не знает запрошенную службу"},
	-28:  {"ServiceLimit", "pair_err_service_limit", "Устройство не даёт открыть ещё одну службу — закройте лишние программы, работающие с ним"},
	-29:  {"MissingPairRecord", "pair_err_missing_pair_record", "На этом компьютере нет записи о сопряжении с устройством"},
	-30:  {"SavePairRecordFailed", "pair_err_save_pair_record_failed", "Не удалось сохранить запись о сопряжении на этом компьютере"},
	-31:  {"InvalidPairRecord", "pair_err_invalid_pair_record", "Запись о сопряжении повреждена: её нужно удалить и сопрячься заново"},
	-32:  {"InvalidActivationRecord", "pair_err_invalid_activation_record", "Устройство не приняло запись активации"},
	-33:  {"MissingActivationRecord", "pair_err_missing_activation_record", "Устройству не хватает записи активации"},
	-34:  {"ServiceProhibited", "pair_err_service_prohibited", "Устройство запрещает эту службу по этому соединению"},
	-35:  {"EscrowLocked", "pair_err_escrow_locked", "Хранилище ключей устройства заблокировано"},
	-36:  {"PairingProhibitedOverThisConnection", "pair_err_pairing_prohibited_connection", "Сопряжение по этому соединению невозможно"},
	-37:  {"FmipProtected", "pair_err_fmip_protected", "Устройство под защитой «Локатора»: сопряжение заблокировано"},
	-38:  {"McProtected", "pair_err_mc_protected", "Устройство ограничено профилем управления (MDM): сопряжение заблокировано"},
	-39:  {"McChallengeRequired", "pair_err_mc_challenge_required", "Для сопряжения нужно подтверждение профиля управления (MDM)"},
	-256: {"UnknownError", "pair_err_unknown_error", "Устройство вернуло ошибку без описания"},
}

// wirelessPairErrorAdvice is added to an error from the classic Apple TV dialog.
// On tvOS 26.4 and newer that dialog runs to the end and then stops on a code
// like -12: the route is closed, and the way that works is CoreDevice on a Mac.
// The sentence names that route; it does not claim the set-top box disappears
// from every other list.
var wirelessPairErrorAdvice = map[int]string{
	-10: "На Apple TV с tvOS 26.4 и новее это классическое сопряжение не завершается — приставку сопрягают на Mac через CoreDevice.",
	-11: "На Apple TV с tvOS 26.4 и новее это классическое сопряжение не завершается — приставку сопрягают на Mac через CoreDevice.",
	-12: "На Apple TV с tvOS 26.4 и новее это классическое сопряжение не завершается — приставку сопрягают на Mac через CoreDevice.",
	-36: "На Apple TV с tvOS 26.4 и новее это классическое сопряжение не завершается — приставку сопрягают на Mac через CoreDevice.",
}

// pairErrorInfo is one pairing failure in the two forms the GUI needs: a sentence
// for anything reading the API, and the pieces the browser translates instead.
// Key, Name and AdviceKey are empty when the tool said something the table does
// not know; Text then carries the raw line, as before.
type pairErrorInfo struct {
	Text      string
	Key       string
	Code      int
	Name      string
	AdviceKey string
}

// lockdownPhraseText builds the Russian sentence for a code, with the number, the
// protocol name and - for the classic Apple TV dialog - the route that works.
func lockdownPhraseText(phrase lockdownErrorPhrase, code int, wireless bool) string {
	text := fmt.Sprintf("%s (код %d, %s).", strings.TrimSuffix(phrase.Text, "."), code, phrase.Name)

	if advice, ok := wirelessPairErrorAdvice[code]; ok && wireless {
		text += " " + advice
	}

	return text
}

// describeLockdownError turns a numeric lockdownd error into a sentence. An
// unknown code returns an empty string and the caller keeps the raw tool line.
func describeLockdownError(code int, wireless bool) string {
	phrase, ok := lockdownErrorPhrases[code]
	if !ok {
		return ""
	}

	return lockdownPhraseText(phrase, code, wireless)
}

// describePairError reads the pairing log and describes what went wrong. The
// tool's own sentence wins when it has one; a bare code is looked up in the
// table; anything else is passed through untouched.
func describePairError(log string, runErr error, wireless bool) pairErrorInfo {
	for _, line := range strings.Split(log, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "ERROR:") {
			continue
		}

		if code, ok := pairErrorNumber(line); ok {
			if phrase, ok := lockdownErrorPhrases[code]; ok {
				info := pairErrorInfo{
					Text: lockdownPhraseText(phrase, code, wireless),
					Key:  phrase.Key,
					Code: code,
					Name: phrase.Name,
				}
				if _, ok := wirelessPairErrorAdvice[code]; ok && wireless {
					info.AdviceKey = pairErrAdviceCoreDeviceKey
				}

				return info
			}
		}

		return pairErrorInfo{Text: line}
	}

	if line := lastLogLine(log); line != "" {
		return pairErrorInfo{Text: line}
	}
	if runErr != nil {
		return pairErrorInfo{Text: runErr.Error()}
	}

	return pairErrorInfo{Text: pairTexts[pairErrFailedKey], Key: pairErrFailedKey}
}

// pairErrorNumber pulls the code out of the line idevicepair prints for every
// error it has no message of its own for: "… returned unhandled error code -12".
func pairErrorNumber(line string) (int, bool) {
	const marker = "unhandled error code "

	index := strings.Index(line, marker)
	if index < 0 {
		return 0, false
	}

	field := line[index+len(marker):]
	if space := strings.IndexAny(field, " \t"); space >= 0 {
		field = field[:space]
	}
	field = strings.Trim(field, ".,;:")

	code, err := strconv.Atoi(field)
	if err != nil {
		return 0, false
	}

	return code, true
}
