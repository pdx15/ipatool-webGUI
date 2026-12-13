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
	// Text is the sentence the GUI shows instead of the bare code.
	Text string
}

var lockdownErrorPhrases = map[int]lockdownErrorPhrase{
	-1:   {"InvalidArgument", "Инструмент обратился к устройству с неверными данными — это ошибка программы, а не устройства."},
	-2:   {"InvalidConf", "Устройство не знает этот компьютер: сопряжение нужно начать заново."},
	-3:   {"PlistError", "Устройство ответило в неизвестном формате."},
	-4:   {"PairingFailed", "Устройство отклонило сопряжение."},
	-5:   {"SslError", "Не удалось установить защищённое соединение с устройством."},
	-6:   {"DictError", "Устройство ответило не тем, что ожидал инструмент."},
	-7:   {"ReceiveTimeout", "Устройство не ответило вовремя."},
	-8:   {"MuxError", "Нет связи со службой устройств (usbmuxd): проверьте, что она запущена."},
	-10:  {"InvalidResponse", "Устройство ответило неожиданно — протокол не совпал."},
	-11:  {"MissingKey", "Устройство не прислало ключ, без которого сопряжение не продолжить."},
	-12:  {"MissingValue", "Устройство не прислало ожидаемое значение на последнем шаге сопряжения."},
	-13:  {"GetProhibited", "Устройство запрещает читать эти данные по этому соединению."},
	-14:  {"SetProhibited", "Устройство запрещает менять эти данные по этому соединению."},
	-15:  {"RemoveProhibited", "Устройство запрещает удалять эти данные по этому соединению."},
	-16:  {"ImmutableValue", "Устройство не разрешает менять это значение."},
	-17:  {"PasswordProtected", "Устройство защищено код-паролем: разблокируйте его и повторите."},
	-18:  {"UserDeniedPairing", "На устройстве отказались от сопряжения."},
	-19:  {"PairingDialogResponsePending", "На устройстве не подтвердили запрос на сопряжение."},
	-20:  {"MissingHostID", "Устройство не знает этот компьютер."},
	-21:  {"InvalidHostID", "Устройство не знает этот компьютер: сопряжение нужно начать заново."},
	-22:  {"SessionActive", "С устройством уже открыт сеанс — закройте его и повторите."},
	-23:  {"SessionInactive", "Сеанс с устройством уже закрыт."},
	-24:  {"MissingSessionID", "Инструмент не передал идентификатор сеанса — это ошибка программы."},
	-25:  {"InvalidSessionID", "Устройство не признало сеанс."},
	-26:  {"MissingService", "Инструмент не указал службу устройства — это ошибка программы."},
	-27:  {"InvalidService", "Устройство не знает запрошенную службу."},
	-28:  {"ServiceLimit", "Устройство не даёт открыть ещё одну службу — закройте лишние программы, работающие с ним."},
	-29:  {"MissingPairRecord", "На этом компьютере нет записи о сопряжении с устройством."},
	-30:  {"SavePairRecordFailed", "Не удалось сохранить запись о сопряжении на этом компьютере."},
	-31:  {"InvalidPairRecord", "Запись о сопряжении повреждена: её нужно удалить и сопрячься заново."},
	-32:  {"InvalidActivationRecord", "Устройство не приняло запись активации."},
	-33:  {"MissingActivationRecord", "Устройству не хватает записи активации."},
	-34:  {"ServiceProhibited", "Устройство запрещает эту службу по этому соединению."},
	-35:  {"EscrowLocked", "Хранилище ключей устройства заблокировано."},
	-36:  {"PairingProhibitedOverThisConnection", "Сопряжение по этому соединению невозможно."},
	-37:  {"FmipProtected", "Устройство под защитой «Локатора»: сопряжение заблокировано."},
	-38:  {"McProtected", "Устройство ограничено профилем управления (MDM): сопряжение заблокировано."},
	-39:  {"McChallengeRequired", "Для сопряжения нужно подтверждение профиля управления (MDM)."},
	-256: {"UnknownError", "Устройство вернуло ошибку без описания."},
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

// describeLockdownError turns a numeric lockdownd error into a sentence. An
// unknown code returns an empty string and the caller keeps the raw tool line.
func describeLockdownError(code int, wireless bool) string {
	phrase, ok := lockdownErrorPhrases[code]
	if !ok {
		return ""
	}

	text := fmt.Sprintf("%s (код %d, %s).", strings.TrimSuffix(phrase.Text, "."), code, phrase.Name)
	if !wireless {
		return text
	}

	if advice := wirelessPairErrorAdvice[code]; advice != "" {
		text += " " + advice
	}

	return text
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
