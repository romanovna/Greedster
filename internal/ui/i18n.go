package ui

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"fyne.io/fyne/v2"
	fynelang "fyne.io/fyne/v2/lang"

	"greedster/internal/ledger"
)

// language is "ru" or "en". Russian is the source: every UI string is written in Russian and
// translated through en. Preset category names are Russian on every device and only shown translated,
// so totals never split into "Продукты" and "Groceries".
// Fyne's own words follow it too, through translateFyne; the table below is for the app's own strings.
var language = "ru"

//go:embed fyne.ru.json
var fyneRu []byte

//go:embed fyne.en.json
var fyneEn []byte

// fyneLanguages are the languages Fyne has words in. It picks one of them by the system's.
var fyneLanguages = []string{"cs", "de", "el", "en", "es", "fr", "ja", "pl", "pt", "pt_BR", "ru", "sv", "ta", "uk", "zh_Hans"}

var fyneSpeaks string // the language Fyne's words are in now, "" for the system's

// translateFyne gives Fyne its own words in the app's language, for whichever language it picks.
func translateFyne() {
	if fyneSpeaks == language {
		return
	}
	fyneSpeaks = language
	words := fyneRu
	if language == "en" {
		words = fyneEn
	}
	for _, l := range fyneLanguages {
		if err := fynelang.AddTranslations(fyne.NewStaticResource(l+".json", words)); err != nil {
			fyne.LogError("Cannot translate Fyne's own words", err)
		}
	}
}

var en = map[string]string{
	"Продукты": "Groceries", "Коммуналка": "Utilities", "Транспорт": "Transport", "Здоровье": "Health",
	"Дети": "Kids", "Одежда": "Clothes", "Развлечения": "Entertainment", "Прочее": "Other",
	"Кафе и рестораны": "Eating out", "Жильё": "Housing", "Связь": "Phone & internet", "Подписки": "Subscriptions",
	"Дом и быт": "Household", "Заправка": "Fuel", "Автосервис": "Car repair", "Мотосервис": "Motorbike repair", "Красота и уход": "Personal care", "Образование": "Education",
	"Спорт": "Sports", "Путешествия": "Travel", "Питомцы": "Pets", "Кредиты": "Loans", "Страховка": "Insurance",
	"Налоги": "Taxes", "Визы и документы": "Visas & documents", "Благотворительность": "Charity",
	"Зарплата": "Salary", "Фриланс": "Freelance", "Подарки": "Gifts",
	"Премия": "Bonus", "Проценты": "Interest", "Инвестиции": "Investments", "Сдача жилья": "Rental income",
	"Кэшбэк": "Cashback", "Возвраты": "Refunds", "Продажа вещей": "Sold items",
	"Доставка еды": "Food delivery", "Уборка и стирка": "Cleaning & laundry", "Техника": "Electronics", "Ремонт": "Renovation",
	"Такси": "Taxi", "Хобби": "Hobbies", "Помощь близким": "Family support", "Комиссии банка": "Bank fees",
	"Налоговый вычет": "Tax refund", "Пенсия и пособия": "Pension & benefits",

	"Январь": "January", "Февраль": "February", "Март": "March", "Апрель": "April", "Май": "May", "Июнь": "June",
	"Июль": "July", "Август": "August", "Сентябрь": "September", "Октябрь": "October", "Ноябрь": "November", "Декабрь": "December",
	"янв": "Jan", "фев": "Feb", "мар": "Mar", "апр": "Apr", "мая": "May", "июн": "Jun",
	"июл": "Jul", "авг": "Aug", "сен": "Sep", "окт": "Oct", "ноя": "Nov", "дек": "Dec",

	"Расход": "Expense", "Доход": "Income",
	"Синхронизация не настроена": "Sync is not set up",
	"Записей за этот месяц нет":  "No entries this month",
	"В минусе":                 "In the red",
	"Отложено %.0f%%":          "Saved %.0f%%",
	"к концу месяца":           "by month end",
	"Добавить":                 "Add",
	"Записи":                   "Entries",
	"Итоги":                    "Totals",
	"Баланс":                   "Balance",
	"Доходы":                   "Income",
	"Расходы":                  "Expenses",
	"Темп расходов":            "Spending pace",
	"к обычному на %d-е число": "vs usual by day %d",
	"к обычному месяцу":        "vs a usual month",
	"Чёрточка: прошлый месяц":  "The tick: last month",
	"Чёрточка: прошлый месяц на %d-е число": "The tick: last month by day %d",
	"от всех\nрасходов":                     "of all\nexpenses",
	"от всех\nдоходов":                      "of all\nincome",
	"к прошлому\nмесяцу":                    "vs last\nmonth",
	"к прошлому\nмесяцу на %s":              "vs last month\nby the %s",
	"к прошлому\nгоду на %s":                "vs last year\nby the %s",
	"к прошлому\nгоду":                      "vs last\nyear",
	"Прошлые месяцы":                        "Previous months",
	"Осталось до обычных расходов":          "Left before a usual month's spending",
	"Сверх обычных расходов":                "Over a usual month's spending",
	"Обычно за месяц ≈ %s":                  "A usual month ≈ %s",
	"≈ %s в день до конца месяца":           "≈ %s a day until month end",
	"Календарь расходов":                    "Spending calendar",
	"Чем ярче, тем больше. Нажмите на день, чтобы открыть его": "Stronger color means more. Tap a day to see its entries",
	"%sк": "%sk",
	"%sм": "%sM",
	"Потрачено %s · записей: %d": "Spent %s · entries: %d",
	"Записей: %d":                "Entries: %d",
	"Открыть в записях":          "Open in Entries",
	"Закрыть":                    "Close",
	"Пн":                         "Mo", "Вт": "Tu", "Ср": "We", "Чт": "Th", "Пт": "Fr", "Сб": "Sa", "Вс": "Su",
	"Понедельник": "Monday", "Вторник": "Tuesday", "Среда": "Wednesday", "Четверг": "Thursday", "Пятница": "Friday",
	"Суббота": "Saturday", "Воскресенье": "Sunday",
	"Категории за полгода":                             "Categories over 6 months",
	"Чем ярче, тем больше; у каждой строки своя шкала": "Stronger color means more; each row has its own scale",
	"к концу месяца ≈ %s":                              "by month end ≈ %s",
	"Баланс по месяцам":                                "Balance by month",
	"Баланс по кварталам":                              "Balance by quarter",
	"Баланс по годам":                                  "Balance by year",
	"%s закрыт в плюсе":                                "%s closed in the black",
	"%s закрыт в минусе":                               "%s closed in the red",
	"%s закрыт в ноль":                                 "%s broke even",
	"%s закрыт":                                        "%s is over",
	"%s ещё идёт":                                      "%s is still running",
	"%s: подводим итоги":                               "%s: adding it up",
	"Осталось дней: %d":                                "Days left: %d",
	"Отложено %.0f%%, цель %d%%":                       "Saved %.0f%%, goal %d%%",
	"Расходы больше доходов":                           "Spending outran income",
	"Весь %d год":                                      "All of %d",
	"Весь год: %s":                                     "Whole year: %s",
	"Итоги квартала":                                   "See the quarter",
	"За 12 месяцев отложено %s":                        "Saved over 12 months: %s",
	"За 12 месяцев расходы больше доходов на %s":       "Over 12 months spending outran income by %s",
	"Кто сколько тратит":                               "Who spends what",
	"Без автора":                                       "No author",
	"С января":                                         "Year to date",
	"за месяц":                                         "vs last month",
	"за квартал":                                       "vs last quarter",
	"за год":                                           "vs last year",
	"Обзор":                                            "Overview",
	"Категории":                                        "Categories",
	"По дням":                                          "By day",
	"Динамика":                                         "Trends",
	"Месяцы":                                           "Months",
	"Кварталы":                                         "Quarters",
	"Годы":                                             "Years",
	"%d кв":                                            "Q%d",
	"%d кв %s":                                         "Q%d %s",
	"%d кв. %d":                                        "Q%d %d",
	"Что изменилось":                                   "What changed",
	"%s против %s":                                     "%s against %s",
	"за те же дни":                                     "the same days",
	"было %s, стало %s":                                "%s before, %s now",
	"Отложено %s, считая с %s":                         "Saved %s, counting from %s",
	"Расходы больше доходов на %s, считая с %s": "Spending outran income by %s, counting from %s",
	"Категории по кварталам":                    "Categories by quarter",
	"Категории по годам":                        "Categories by year",
	"Подорожали регулярные платежи":             "Regular payments that went up",
	" · было %s · с %s":                         " · was %s · since %s",
	"По магазинам, месяцам и годам":             "By shop, month and year",
	"По заметкам, месяцам и годам":              "By note, month and year",
	"Ещё категорий: %d":                         "More categories: %d",
	"Свернуть":                                  "Show less",
	"Нет данных":                                "No data",
	"Наверх":                                    "To the top",
	"Безопасность":                              "Security",
	"Записи и файлы":                            "Entries and files",
	"Внешний вид":                               "Appearance",
	"Нет данных за этот месяц":                  "No data this month",
	"Без учёта %s":                              "%s left out",
	"В $ без учёта %s":                          "%s left out in $",
	"%s без учёта %s":                           "%s without %s",
	"курс ещё не загружен":                      "rate not loaded yet",
	"курсов до 6 марта 2024 нет":                "no rates before 6 March 2024",
	"В %s без учёта %s, в $ без учёта %d":       "%[2]s left out in %[1]s, %[3]d in $",
	"укажите категорию":                         "choose a category",
	"1234,50":                                   "1234.50",
	"нужна сумма больше нуля, до 2 знаков после запятой": "a positive amount, up to 2 decimals",
	"Новая запись":    "New entry",
	"Изменить запись": "Edit entry",
	"Тип":             "Type",
	"Дата":            "Date",
	"Категория":       "Category",
	"Сумма":           "Amount",
	"Валюта":          "Currency",
	"Заметка":         "Note",
	"укажите дату":    "choose a date",
	"Сегодня":         "Today",
	"Вчера":           "Yesterday",
	"Поиск":           "Search",
	"Поиск или новая категория": "Search or new category",
	"Частые":          "Used most",
	"Все":             "All",
	"Создать «%s»":    "Create “%s”",
	"Выбрать":         "Choose",
	"Удалить запись?": "Delete entry?",
	"Запись изменилась. Удалить?": "The entry has changed. Delete it?",

	"Папа, Мама…":    "Dad, Mom…",
	"как вас зовут?": "what is your name?",
	"Пользователь":   "User",
	"Этим именем подписываются новые записи": "Signs your new entries",
	"Устройства не видят друг друга?":        "Devices can't see each other?",
	"В одной сети Wi-Fi устройства находят друг друга сами. Если не нашли, впишите IP-адрес или сетевое имя другого устройства, по одному в строке": "On one Wi-Fi network devices find each other by themselves. If they don't, enter another device's IP or computer name, one per line",
	"Адреса устройств":             "Device addresses",
	"Адреса этого устройства":      "This device's addresses",
	"Настройки":                    "Settings",
	"Язык":                         "Language",
	"Сохранить":                    "Save",
	"Отмена":                       "Cancel",
	"Добро пожаловать в Greedster": "Welcome to Greedster",
	"Код семьи":                    "Family code",
	"Вставьте или впишите код":     "Paste or type the code",
	"Очистите поле, чтобы получить новый код": "Clear the field to get a new code",
	"код неполный или с опечаткой":            "incomplete code or a typo",
	"На новом телефоне выберите «Войти по коду» и нажмите «QR». На уже настроенном нажмите значок камеры в поле «Код семьи»": "On a new phone, choose “Join with a code” and tap “QR”. On one already set up, tap the camera icon in the “Family code” field",
	"Наведите камеру на QR-код семьи на другом устройстве":                                                                   "Point the camera at the family's QR code on another device",
	"Камера недоступна. Разрешите её для Greedster в настройках телефона или введите код семьи вручную":                      "The camera is not available. Allow it for Greedster in the phone's settings, or type the family code in",
	"Наведите камеру на QR-код чека или на строку с итогом":                                                                  "Point the camera at the receipt's QR code or the line with the total",
	"Вижу текст, ищу сумму. Не двигайте телефон":                                                                             "I see text, looking for the amount. Hold the phone still",
	"Сумму пока не разобрать. Поднесите камеру ближе к строке с итогом":                                                      "The amount is not clear yet. Move the camera closer to the line with the total",
	"Камера недоступна. Разрешите её для Greedster в настройках телефона или введите сумму вручную":                          "The camera is not available. Allow it for Greedster in the phone's settings, or type the amount in",
	"С чека. Проверьте сумму, валюту и дату":                                                                                 "From the receipt. Check the amount, currency and date",
	"Начать":        "Get started",
	"Семья":         "Family",
	"Войти по коду": "Join with a code",
	"Если семья уже пользуется Greedster на другом устройстве, войдите по коду":                      "If the family already uses Greedster on another device, join with a code",
	"Записи хранятся только на ваших устройствах. Другие устройства подключите потом, по коду семьи": "Your entries are kept only on your devices. You can add other devices later with the family code",
	"Записи останутся, но код семьи будет новым":                                                     "The entries stay, but the family gets a new code",
	"Код есть на другом устройстве семьи: откройте там «Настройки» и нажмите на название семьи":      "The code is on another family device: open “Settings” there and tap the family's name",
	"Выберите «Новая семья» или «Войти по коду»":                                                     "Choose “New family” or “Join with a code”",
	"Введите код семьи или выберите «Новая семья»":                                                   "Enter the family code or choose “New family”",
	"Запишите первый расход:\nвыберите категорию\nили нажмите «+»":                                   "Add your first expense:\npick a category or tap +",
	"Записи семьи появятся сами.\nОткройте Greedster на другом\nустройстве в той же сети Wi-Fi":      "The family's entries will appear here\nonce Greedster is open on another\nfamily device on the same Wi-Fi",

	"Как пользоваться":   "How to use Greedster",
	"Семья и устройства": "Family and devices",
	"Добавить запись":    "Add an entry",
	"Нажмите «+» внизу, чтобы записать расход или доход. Валюта у каждой записи своя, а итоги считаются в основной валюте по курсу на дату записи. Её можно сменить в настройках.": "Tap + at the bottom to add an expense or income. Each entry keeps its own currency; totals are in the main currency at the rate on the entry's date. You can change the main currency in the settings.",
	"Записать по чеку": "Add from a receipt",
	"Сканировать чек":  "Scan receipt",
	"Нажмите в новой записи «Сканировать чек» и наведите камеру на чек: сумма и дата впишутся сами.": "In a new entry, tap “Scan receipt” and point the camera at the receipt: the amount and date fill in by themselves.",
	"Загрузить выписку банка": "Import a bank statement",
	"Операции из PDF станут записями. Известным магазинам приложение само поставит категорию, остальное попадёт в «Прочее».": "The transactions in the PDF become entries. Well-known shops get a category automatically, the rest go to “Other”.",
	"Можно и так: нажмите и удерживайте «+» внизу.":      "You can also press and hold + at the bottom.",
	"Можно и так: щёлкните правой кнопкой по «+» внизу.": "You can also right-click + at the bottom.",
	"Загрузить":                      "Import",
	"Вышла версия %s":                "Version %s is out",
	"Что нового":                     "What's new",
	"Версия %s":                      "Version %s",
	"О программе":                    "About",
	"Исходный код":                   "Source code",
	"Лицензии":                       "Licenses",
	"GNU GPL v3.0 или более поздняя": "GNU GPL v3.0 or later",
	"Скачайте новую версию, закройте Greedster и установите её поверх старой: записи останутся.": "Download the new version, close Greedster and install it over the old one: your entries stay.",
	"Скачать": "Download",
	"Изменить или удалить запись":                  "Edit or delete an entry",
	"Нажмите на запись, чтобы изменить её.":        "Tap an entry to edit it.",
	"Чтобы удалить, нажмите и удерживайте.":        "To delete it, press and hold.",
	"Чтобы удалить, щёлкните правой кнопкой мыши.": "To delete it, right-click.",
	"Найти запись": "Find an entry",
	"Нажмите на категорию над списком, чтобы видеть только её записи. Поиск понимает магазины, суммы и даты: «бензин», «%s», «октябрь 2025».": "Tap a category above the list to see only its entries. Search understands shops, amounts and dates: “fuel”, “%s”, “October 2025”.",
	"Другой месяц": "Another month",
	"Проведите пальцем по шапке влево или вправо либо нажмите стрелку. Чтобы выбрать любой другой месяц, нажмите на название.": "Swipe left or right across the header, or tap an arrow. To jump to any other month, tap the month's name.",
	"Стрелки вверху листают месяцы. Нажмите на название месяца, чтобы выбрать любой другой.":                                   "The arrows at the top move one month at a time. Tap the month's name to jump to any other.",
	"Ежемесячные записи": "Monthly entries",
	"Отметьте в записи «Повторять каждое…», и такая же будет появляться сама каждый месяц. Удобно для квартплаты, подписок и зарплаты.": "Tick “Repeat monthly…” in an entry, and the app adds the same one every month. Handy for rent, subscriptions and salary.",
	"Цель накоплений":                         "Savings goal",
	"Доля дохода, при которой хомяк доволен":  "Income share that makes the hamster happy",
	"Одна на семью, прошлые месяцы не меняет": "One per family, past months keep theirs",
	"Хомяк": "The hamster",
	"Показывает, чем закончится месяц: грустит, если расходы превысят доходы, и доволен, если останется не меньше %d%% дохода. Эту цель можно сменить в настройках.": "Shows how the month will end: sad if you spend more than you earn, happy if you keep at least %d%% of your income. You can change this goal in the settings.",
	"Доходы и расходы в сравнении с прошлым месяцем и с этим же месяцем год назад. Ниже видно, сколько осталось до обычных расходов.":                                "Income and expenses compared with last month and with the same month last year. Below: how much is left before you reach a usual month's spending.",
	"Нажмите на категорию, чтобы увидеть, в каких магазинах и сколько потрачено за месяц, за 12 месяцев или за всё время.":                                           "Tap a category to see which shops the money went to: this month, over 12 months or of all time.",
	"Чем ярче цвет, тем больше потрачено за день. Нажмите на день, чтобы увидеть его записи.":                                                                        "The stronger the color, the more you spent that day. Tap a day to see its entries.",
	"Закроется %s. Добавьте записи, которых не хватает":                                                                                                              "Closes on %s. Add the entries still missing",
	"Что изменилось по сравнению с прошлым месяцем, кварталом или годом и в каких категориях. Здесь же видно, сколько отложено и закрыт ли квартал в плюсе.":         "What changed from last month, quarter or year, and in which categories. It also shows how much you saved and whether a quarter closed in the black.",
	"Подключить другое устройство": "Connect another device",
	"Greedster будет спрашивать отпечаток или PIN телефона при запуске и после минуты вне экрана. Так записи не увидит тот, кому вы дали телефон.":       "Greedster will ask for your fingerprint or the phone's PIN when it starts and after a minute off the screen, so whoever you hand the phone to does not see the entries.",
	"На другом телефоне выберите «Войти по коду», нажмите «QR» и наведите камеру на код. На компьютере вставьте или впишите код: он в настройках семьи.": "On the other phone, choose “Join with a code”, tap “QR” and point the camera at the code. On a computer, paste or type the code: it is in the family's settings.",
	"Показать QR-код": "Show the QR code",
	"Устройства семьи сами обмениваются записями, когда Greedster открыт на них одновременно и они в одной сети Wi-Fi.": "The family's devices sync by themselves when Greedster is open on them at the same time, on the same Wi-Fi network.",
	"Передать записи файлом": "Send entries as a file",
	"Если устройства не бывают в одной сети Wi-Fi, сохраните файл семьи, отправьте его и загрузите на другом устройстве.": "If your devices are never on the same Wi-Fi network, save the family file, send it and import it on the other device.",
	"Несколько семей": "Several families",
	"Например, своя и бабушкина: их записи не смешиваются.": "Yours and Grandma's, for example: their entries never mix.",
	"Если запись пропала": "If an entry is gone",
	"Удалённую запись можно вернуть, если она успела попасть в копию: Greedster сохраняет копию всех записей раз в день.": "You can bring back a deleted entry if a backup has it: Greedster backs up all entries once a day.",

	"У устройства %s другой код семьи «%s»":     "Device %s has another code for the family “%s”",
	"Устройство %s вышло из семьи «%s»":         "Device %s left the family “%s”",
	"У устройства %s ещё старый код семьи «%s»": "Device %s still has the old code of the family “%s”",

	"Синхронизация":                    "Sync",
	"Поиск: заметка, категория, автор": "Search: note, category, author",
	"Ничего не найдено":                "Nothing found",
	"Найдено %d":                       "Found %d",
	"потрачено %s":                     "spent %s",
	"получено %s":                      "received %s",
	"Другие заметки":                   "Other notes",
	"Без заметки":                      "No note",
	"Месяц":                            "Month",
	"12 месяцев":                       "12 months",
	"Всё время":                        "All time",
	"больше %s":                        "over %s",
	"до %s":                            "under %s",
	"выходные":                         "weekends",
	" · нет записей со словом «%s»":    " · no entries with “%s”",
	" · нет записей, где есть всё сразу": " · no entries with all of it at once",
	"из них в «Прочем» %d на %s":         "of them in “Other” %d for %s",
	"Больше всего: %s, %s":               "The most: %s, %s",
	"В среднем за полный месяц %s":       "A full month on average: %s",
	"Изменить": "Edit",
	"Переименовать категорию": "Rename category",
	"Изменить категорию":      "Edit category",
	"Название":                "Name",
	"Иконка":                  "Icon",
	"Записей: %d. Объединить «%s» с «%s»? Разделить их потом не получится.":                        "Entries: %d. Merge “%s” into “%s”? They cannot be told apart afterwards.",
	"Записей: %d. Переименовать «%s» в «%s»?":                                                      "Entries: %d. Rename “%s” to “%s”?",
	"Других устройств семьи не видно: введите на них её код":                                       "No other family devices in sight: enter the family code on them",
	"Рядом устройства других семей: %d":                                                            "Devices of other families nearby: %d",
	"Не удалось узнать сети устройства, синхронизация только по адресам устройств из настроек: %v": "Cannot tell this device's networks, syncing only with the device addresses in settings: %v",
	"Порт %d недоступен, синхронизация только по адресам устройств из настроек: %v":                "Port %d is unavailable, syncing only with the device addresses in settings: %v",
	"Сегодняшняя копия записей семьи «%s» не сохранена, повторю в течение часа: %v":                "No backup of the family “%s” today, trying again within the hour: %v",
	"Одна из семей не открылась, её файлы остались на месте: %v":                                   "One of the families did not open, its files are where they were: %v",
	"Семья «%s» не открылась: %v. Вернуть её из копии можно в настройках, «Все семьи»":             "The family “%s” did not open: %v. You can bring it back from a backup in the settings, “All families”",
	"Ежемесячные записи семьи «%s» не добавлены, повторю в течение часа: %v":                       "Monthly entries of the family “%s” were not added, trying again within the hour: %v",
	"Нет связи с %s: %v":         "Cannot reach %s: %v",
	"Синхронизировано с %s в %s": "Synced with %s at %s",
	"На устройстве %s другая версия Greedster: поставьте на все устройства одинаковую": "Device %s runs another version of Greedster: install one version on every device",
	"Давно не было синхронизации: %s":                                                  "Not synced for a while: %s",
	"%d дн. назад": "%d days ago",
	"сегодня":      "today",
	"вчера":        "yesterday",
	"Не удалось открыть базу: %v": "Cannot open the database: %v",

	"Восстановить из копии":  "Restore from a backup",
	"Удалённые записи":       "Deleted entries",
	"Удалено %s":             "Deleted %s",
	"Возвращено записей: %d": "Entries brought back: %d",
	"Вернуть (%d)":           "Bring back (%d)",
	"Возвращать нечего. Запись, удалённая в день добавления, в копию не попадает.": "Nothing to bring back. An entry deleted the day it was added is in no backup.",
	"Восстановить":               "Restore",
	"Копия":                      "Backup",
	"Копий пока нет":             "No backups yet",
	"Восстановить записи семьи?": "Restore the family's entries?",
	"Записи на всех устройствах семьи станут такими, как в копии от %s: внесённые и загруженные позже удалятся, изменённые и удалённые вернутся. Текущие записи сохранятся отдельной копией, так что восстановление можно отменить.": "Entries on every family device will go back to the backup of %s: ones entered or imported later are deleted, changed and deleted ones come back. The current entries are saved as a separate backup, so the restore can be undone.",
	"%s · записей: %d":                 "%s · entries: %d",
	" · до восстановления":             " · before the restore",
	"записей: %d":                      "entries: %d",
	"В копии записей: %d, сейчас: %d.": "Entries in the backup: %d, now: %d.",

	"Сделать новый код": "Make a new code",
	"Кода семьи «%s» на этом устройстве нет. Он может быть на другом устройстве семьи. С новым кодом записи останутся, но его придётся ввести на всех её устройствах.": "This device has no code of the family “%s”. Another device of the family may have it. With a new code the entries stay, but it has to be entered on every device of the family.",
	"Новый код семьи": "New family code",
	"Записей в семье «%s»: %d. Новый код — для этой же семьи или для другой?":                    "Entries in the family “%s”: %d. Is the new code for this family or another one?",
	"Это код семьи «%s», из которой вы вышли. В семье «%s» записей: %d. Это одна и та же семья?": "This is the code of the family “%s”, which you left. Entries in the family “%s”: %d. Are they one and the same family?",
	"Файлы семьи, сохранённые раньше, откроются только со старым кодом: сохраните новый.":        "Family files saved before open only with the old code: save a new one.",
	"Объединяю записи…":                 "Joining the entries…",
	"Та же семья — записи остаются":     "Same family: entries stay",
	"Та же семья — записи объединятся":  "Same family: entries are joined",
	"Другая семья — откроется отдельно": "Another family: opens separately",

	"Без названия":                    "Unnamed",
	"Добавить семью":                  "Add a family",
	"Новая семья":                     "New family",
	"Название семьи":                  "Name of the family",
	"Ивановы, Бабушка…":               "The Smiths, Grandma…",
	"Видно на всех устройствах семьи": "Every device in the family sees it",
	"Семья «%s»":                      "Family “%s”",
	"Все семьи":                       "All families",
	"Вы вышли: %s":                    "You left: %s",
	"Пользователь, название и код":    "User, name and code",
	"Тема":                      "Theme",
	"Как в системе":             "Same as the system",
	"Светлая":                   "Light",
	"Тёмная":                    "Dark",
	"Неделя начинается":         "Week starts",
	"Основная валюта":           "Main currency",
	"Одна на всю семью":         "One for the whole family",
	"с понедельника":            "on Monday",
	"с воскресенья":             "on Sunday",
	"Вход по отпечатку или PIN": "Unlock with fingerprint or PIN",
	"Вход в Greedster":          "Open Greedster",
	"Включён":                   "On",
	"Выключен":                  "Off",
	"Настройки этого устройства потерялись и начаты заново: язык, тема, адреса других устройств.": "The settings of this device were lost and start anew: language, theme, addresses of other devices.",
	"Записей это не касается.": "The entries are not affected.",
	"Проверьте, какая семья на экране: могла открыться не та, что раньше.":                  "Check which family is on screen: it may not be the one from before.",
	"Вход по отпечатку или PIN включён на всякий случай. Выключить его можно в настройках.": "Unlock with fingerprint or PIN is on, just in case. You can turn it off in the settings.",
	"Сначала включите блокировку экрана в настройках телефона":                              "Set up a screen lock in the phone's settings first",
	"Выйти из семьи":       "Leave the family",
	"Выйти":                "Leave",
	"Выйти из семьи «%s»?": "Leave the family “%s”?",
	"Это код семьи «%s»":   "This is the code of the family “%s”",
	"код семьи больше не читается на этом устройстве. Введите его ещё раз в настройках семьи: он есть на других её устройствах": "the family code can no longer be read on this device. Enter it again in the family's settings: its other devices have it",
	"Семья «%s»: %w": "Family “%s”: %w",
	"Эта семья уже есть на устройстве":                                                          "This family is on the device already",
	"На других устройствах семьи записи останутся. До %s можно вернуться без кода.":             "The entries stay on the family's other devices. You can come back without the code until %s.",
	"Вернуться можно до %s. Потом записи пропадут навсегда: других устройств у семьи не видно.": "You can come back until %s. Then the entries are gone for good: the family has no other device in sight.",
	"Вернуться в семью":         "Return to a family",
	"Вы вышли · хранится до %s": "You left · kept until %s",
	"Вернуть":                   "Bring back",
	"Файл повреждён":            "The file is damaged",
	"копия от %s":               "backup of %s",
	"Вернуть семью?":            "Bring back the family?",
	"Возвращаю семью…":          "Bringing the family back…",
	"Записи семьи «%s» вернутся из копии от %s вместе с теми, что ещё читаются в повреждённом файле. Остальные придут с других устройств семьи.": "The entries of the family “%s” come back from the backup of %s, with those that can still be read in the damaged file. The rest come from the family's other devices.",
	"Удалить": "Delete",
	"Удалить семью «%s» с устройства?":                             "Delete the family “%s” from this device?",
	"На других устройствах семьи записи останутся.":                "The entries stay on the family's other devices.",
	"Записи пропадут навсегда: других устройств у семьи не видно.": "The entries are gone for good: the family has no other device in sight.",

	"Дублировать":                      "Duplicate",
	"Повторять каждое %s":              "Repeat monthly on the %s",
	"Выгрузить в CSV":                  "Export to CSV",
	"Файл больше 32 МБ":                "The file is over 32 MB",
	"Файл слишком большой для выписки": "The file is too big for a bank statement",
	"Данных семьи больше, чем синхронизация передаёт за раз: нужна новая версия приложения": "The family's data is more than one sync carries: a newer version of the app is needed",
	"Загрузить из файла":   "Import from a file",
	"Сохранить файл семьи": "Save a family file",
	"Готовлю файл…":        "Preparing the file…",
	"Читаю файл…":          "Reading the file…",
	"Файл сохранён. Он откроется только с кодом семьи: храните код отдельно и от файла, и от этого устройства.": "The file is saved. It opens only with the family code: keep the code away from both the file and this device.",
	"Сохраняю файл…":                    "Saving the file…",
	"Файл не сохранён: %w":              "The file is not saved: %w",
	"Файл не сохранён":                  "The file is not saved",
	"Заменить файл?":                    "Replace the file?",
	"Файл с таким именем уже есть:\n%s": "There is already a file with this name:\n%s",
	"Папка с таким именем уже есть.\nВведите другое имя файла.": "A folder has this name already.\nEnter another file name.",
	"Папка не создана": "The folder is not created",
	"Личная папка":     "Home",
	"Компьютер":        "Computer",
	"Рабочий стол":     "Desktop",
	"Документы":        "Documents",
	"Загрузки":         "Downloads",
	"Музыка":           "Music",
	"Изображения":      "Pictures",
	"Видео":            "Videos",
	"он записался не целиком, выберите другую папку":                                                "not all of it was written, choose another folder",
	"Загружено в семью «%s», обновлено записей: %d":                                                 "Loaded into the family “%s”, entries updated: %d",
	"Всё из этого файла здесь уже есть. Удалённое он не вернёт: для этого есть «Удалённые записи».": "Everything in the file is already here. It does not bring deleted entries back: use “Deleted entries” for them.",
	"Файл другой семьи или со старым кодом: он откроется только с тем кодом, с которым сохранён":    "The file is from another family or was saved under an old code: it opens only with the code it was saved under",
	"Файл сохранён более новой версией Greedster: обновите приложение":                              "The file was saved by a newer version of Greedster: update the app",
	"Файл повреждён или скачан не целиком":                                                          "The file is damaged or was not downloaded whole",
	"Автор": "Author",
	"Записей в файле: %d. Загрузить?":                "Entries in the file: %d. Import them?",
	"Добавлено: %d, уже были: %d":                    "Added: %d, already there: %d",
	"не удалось прочитать PDF: %v":                   "could not read the PDF: %v",
	"кавычка не на месте":                            "a quote out of place",
	"файл пустой":                                    "the file is empty",
	"файл не в UTF-8: сохраните его как «CSV UTF-8»": "the file is not in UTF-8: save it as “CSV UTF-8”",
	"нет колонки «%s»":                               `no "%s" column`,
	"строка %d: %v":                                  "row %d: %v",
	"непонятная дата %q":                             "unreadable date %q",
	"тип — «Расход» или «Доход»":                     `type is "Expense" or "Income"`,
	"валюта — одна из %s":                            "currency is one of %s",
	"неверный ID %q":                                 "bad ID %q",

	// Why something failed, after a colon or alone.
	"файл повреждён": "the file is damaged",
	"файл повреждён. Закройте Greedster и откройте снова":                        "the file is damaged. Close Greedster and open it again",
	"файл повреждён. Смахните Greedster из недавних приложений и откройте снова": "the file is damaged. Swipe Greedster out of the recent apps and open it again",
	"на диске нет места, освободите его":                                         "the disk is full, free some space",
	"файл не открывается. Если он в облаке, проверьте интернет":                  "the file does not open. If it is in a cloud, check the internet connection",
	"нет доступа к файлу или папке, проверьте права и место на диске":            "no access to the file or folder, check its permissions and the free space",
	"копия пропала или повреждена, выберите другую":                              "the backup is gone or damaged, choose another one",
	"запись удалили на другом устройстве":                                        "the entry was deleted on another device",
	"Записи с %s не сохранены на этом устройстве: %v":                            "Entries from %s are not saved on this device: %v",
	"неверный адрес, исправьте его в настройках":                                 "wrong address, correct it in the settings",
	"устройство с таким именем не найдено: оно выключено, спит или имя неверное": "no device of this name is found: it is off, asleep or the name is wrong",
	"Greedster на нём не запущен":                                                "Greedster is not running there",
	"посмотрите, что пишет Greedster на нём":                                     "see what Greedster says there",
	"откройте на нём Greedster, а если он открыт, проверьте сеть и брандмауэр":   "open Greedster there, and if it is open, check the network and the firewall",
	"его заняла другая программа, закройте её":                                   "another program uses it, close that program",
	"система не даёт его открыть":                                                "the system does not let the app open it",

	"Выбрать файл":                   "Choose a file",
	"Подойдёт любой из этих файлов:": "Any of these files will do:",
	"Этот файл не подходит. Загрузить можно выписку банка в PDF, таблицу CSV или файл семьи": "This file won't do. You can import a bank statement in PDF, a CSV table or a family file",
	"Выписка банка":    "Bank statement",
	"PDF, не скан: %s": "PDF, not a scan: %s",
	"Таблица CSV":      "CSV table",
	"Выгруженная из Greedster или с теми же колонками": "Exported from Greedster or with the same columns",
	"Файл семьи": "Family file",
	"Сохранённый в Greedster на другом устройстве или ваша копия": "Saved in Greedster on another device, or your own copy",
	"Пароль":                                     "Password",
	"Открыть":                                    "Open",
	"Неверный пароль":                            "Wrong password",
	"Выписка защищена паролем":                   "Password-protected statement",
	"Читаю выписку…":                             "Reading the statement…",
	"Читаю копии…":                               "Reading the backups…",
	"Восстанавливаю записи…":                     "Restoring the entries…",
	"Операций в выписке: %d, новых: %d.":         "Transactions in the statement: %d, new: %d.",
	"Загружены раньше: %d.":                      "Imported before: %d.",
	"Сверено с внесёнными вручную: %d.":          "Already typed by hand: %d.",
	"Из них сумма станет как в выписке: %d.":     "Of these, amounts to be corrected: %d.",
	"Переводы внутри семьи, не загружаются: %d.": "Transfers within the family, left out: %d.",
	"Внесены вручную, в выписке не найдены: %d.": "Typed by hand, not found in the statement: %d.",
	"Возможно, внесены дважды: %d.":              "Possibly entered twice: %d.",
	"Загрузить?":                                 "Import?",
	"сверено с выпиской":                         "confirmed by a statement",
	"Уже загруженные переводы внутри семьи будут удалены: %d.":    "Transfers within the family imported earlier will be deleted: %d.",
	"неизвестная выписка: читаю PDF только от %s":                 "unknown statement: PDFs can be read only from %s",
	"непонятная строка выписки: %s":                               "unreadable statement line: %s",
	"%s: сумма не сходится с остатком":                            "%s: the amount does not match the balance",
	"итоги выписки не сходятся с операциями, ничего не загружено": "the statement totals do not match its transactions; nothing imported",
}

// languages are the choices in settings, shown in their own language.
var languages = []struct{ code, name string }{{"ru", "Русский"}, {"en", "English"}}

func tr(s string) string {
	if t, ok := en[s]; ok && language == "en" {
		return t
	}
	return s
}

// num is the number format of the current language.
func num() ledger.Format {
	if language == "en" {
		return ledger.EN
	}
	return ledger.RU
}

// systemLanguage: Russian systems get RU, everything else EN.
func systemLanguage() string {
	if strings.HasPrefix(string(fynelang.SystemLocale()), "ru") {
		return "ru"
	}
	return "en"
}

// categoryName is a stored category as shown. Only a preset is translated: a name of the family's own that is also a word
// of the interface, as "Музыка", stays as typed, or "Music" typed in English would make a second one that looks the same.
func categoryName(category string) string {
	if isPreset(category) {
		return tr(category)
	}
	return category
}

// categoryKey is the way back from categoryName. It maps a category, in either language, any letter case and with ё or е,
// to its stored name: a preset's Russian one, else the spelling in used (the family's categories, most used first),
// so "кот" never splits off from "Кот", nor "Пес" from "Пёс". A new category is stored tidied.
func categoryKey(s string, used []string) string {
	s = tidyCategory(s)
	for _, c := range slices.Concat(expenseCategories, incomeCategories) {
		if sameCategory(c, s) || sameCategory(en[c], s) {
			return c
		}
	}
	for _, c := range used {
		if sameCategory(c, s) {
			return c
		}
	}
	return s
}

// yo spells ё as е: Russians write either, and both mean the same word.
var yo = strings.NewReplacer("ё", "е", "Ё", "Е")

func sameCategory(a, b string) bool {
	return strings.EqualFold(yo.Replace(tidyCategory(a)), yo.Replace(tidyCategory(b)))
}

// lookalikes turns Latin letters into the Cyrillic ones they look like, for a word typed partly in the wrong layout.
var lookalikes = strings.NewReplacer(
	"A", "А", "B", "В", "C", "С", "E", "Е", "H", "Н", "K", "К", "M", "М", "O", "О", "P", "Р", "T", "Т", "X", "Х", "Y", "У",
	"a", "а", "c", "с", "e", "е", "k", "к", "o", "о", "p", "р", "x", "х", "y", "у",
)

// tidyCategory keeps single spaces between words and fixes a word that mixes Latin and Cyrillic letters,
// like "Cпорт" with a Latin C; a word all in Latin, like "Netflix", is left as typed.
func tidyCategory(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if strings.ContainsFunc(w, isCyrillic) && strings.ContainsFunc(w, isLatin) {
			words[i] = lookalikes.Replace(w)
		}
	}
	return strings.Join(words, " ")
}

func isCyrillic(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }
func isLatin(r rune) bool    { return unicode.Is(unicode.Latin, r) }

// translated is list as shown: each by as, tr or categoryName.
func translated(list []string, as func(string) string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = as(s)
	}
	return out
}

// ordinal is day d of a month as the repeat box names it: "16-е", "16th".
func ordinal(d int) string {
	if language != "en" {
		return fmt.Sprintf("%d-е", d)
	}
	suffix := "th"
	if s, ok := map[int]string{1: "st", 2: "nd", 3: "rd"}[d%10]; ok && d/10 != 1 { // 11th to 13th
		suffix = s
	}
	return fmt.Sprintf("%d%s", d, suffix)
}

// records counts entries in the genitive "без учёта" takes: 1 записи, 2 записей, 21 записи.
func records(n int) string {
	switch {
	case language == "en" && n == 1:
		return "1 entry"
	case language == "en":
		return fmt.Sprintf("%d entries", n)
	case n%10 == 1 && n%100 != 11:
		return fmt.Sprintf("%d записи", n)
	}
	return fmt.Sprintf("%d записей", n)
}

// missingText says how many entries the sums in the main currency and those in $ leave out, the first of them dated since,
// and why; beside a sum in the main one alone both are its count.
func missingText(inMain, inUSD int, since string) string {
	return leftOut(inMain, inUSD) + ": " + noRate(since)
}

// noRate says why an entry of date has no rate: it is still to come, or never will as the source began at ledger.RatesFrom.
func noRate(date string) string {
	if date < ledger.RatesFrom {
		return tr("курсов до 6 марта 2024 нет")
	}
	return tr("курс ещё не загружен")
}

// leftOut is missingText without the reason, for a narrow place.
func leftOut(inMain, inUSD int) string {
	switch inMain {
	case 0:
		return fmt.Sprintf(tr("В $ без учёта %s"), records(inUSD))
	case inUSD:
		return fmt.Sprintf(tr("Без учёта %s"), records(inMain))
	}
	return fmt.Sprintf(tr("В %s без учёта %s, в $ без учёта %d"), mainSign(), records(inMain), inUSD)
}
