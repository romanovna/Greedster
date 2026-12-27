package samples

// Statements both the parser tests (importer) and the end-to-end ones (ui) import.

// DoeKBank is the statement whose transactions, and so whose parsed entries, KBankLocked holds: three
// withdrawals, one deposit, details wrapped onto a second line, the balance carried to page 2. The locked file keeps
// an older hand-placed layout, made outside the repo with recursiveai.org/go/onepdf, which cannot be regenerated here.
var DoeKBank = Statement{Holder: "MR. JOHN DOE", Account: "145-3-12345-0", Opening: 100000, PerPage: 3, Txs: []Tx{
	{Date: "2026-12-01", Time: "12:53", Desc: []string{"Transfer Withdrawal"}, Amount: -17000, Channel: "K PLUS", Details: []string{"To PromptPay X1234 SOMCHAI"}},
	{Date: "2026-12-03", Time: "08:59", Desc: []string{"Transfer Deposit"}, Amount: 500000, Channel: "Other Bank", Details: []string{"From X5678 MS. EXAMPLE"}},
	{Date: "2026-12-04", Time: "09:02", Desc: []string{"Payment"}, Amount: -450000, Channel: "K PLUS", Details: []string{"Paid for Ref X0016 Rent Co.,", "LTD."}},
	{Date: "2026-12-05", Time: "10:00", Desc: []string{"Debit Card Spending"}, Amount: -8000, Channel: "EDC/E-Commerce", Details: []string{"Ref Code EDC64445"}},
}}

// IvanovaBSPB is Mama's Bank Saint Petersburg statement: her salary, two payments and a transfer to Papa.
var IvanovaBSPB = Statement{Holder: "Иванова Мария Петровна", Account: "40817 810 0 0000 0000001",
	From: "2026-08-01", To: "2026-08-31", Opening: 2000000, Txs: []Tx{
		{Date: "2026-08-01", Amount: -30000, Desc: []string{`ПАО "БАНК "САНКТ-ПЕТЕРБУРГ"`, "47422810000000000001"}, Details: []string{`Оплата за телефон в "MTS SPb"`, "НДС не облагается."}},
		{Date: "2026-08-14", Amount: 12345678, Desc: []string{`АО "АЛЬФА-БАНК"`}, Details: []string{"ЗАРАБОТНАЯ ПЛАТА."}},
		{Date: "2026-08-21", Amount: -123456, Desc: []string{"SHOP,ul Sadovaya", "Sankt-Peterbu, RU"}, Details: []string{"Покупка товара 19.08.2026", "17:50 карта *1234"}},
		{Date: "2026-08-25", Amount: -5000000, Desc: []string{"Иванов Иван Иванович", "40817810000000000002"}, Details: []string{"Перевод денежных средств", ". Интернет-банк"}},
	}}

// Papa's Russian accounts: salary to Sber, from there to VTB, from VTB to Halva.
var (
	PetrovSber = Statement{Holder: "Петров Пётр Петрович", Account: "40817 810 9 0000 0000001", From: "2026-12-10", To: "2026-12-16", Opening: 500000, Txs: []Tx{
		{Date: "2026-12-11", Time: "12:30", Category: "Супермаркеты", Amount: -145000, Desc: []string{"MAGNIT MM. Операция по карте ****0002"}},
		{Date: "2026-12-12", Time: "11:20", Category: "Перевод СБП", Amount: -100000, Desc: []string{"Перевод в VTB. Операция по счету ****0001"}},
		{Date: "2026-12-16", Time: "10:15", Category: "Прочие операции", Amount: 1230000, Desc: []string{"Зарплата от ООО Ромашка. Операция по счету", "****0001"}},
	}}
	PetrovVTB = Statement{Holder: "Петров Пётр Петрович", Account: "40817810000000000002", Opening: 200000, Txs: []Tx{
		{Date: "2026-12-12", Amount: 100000, Desc: []string{"ПЕТРОВ ПЁТР", "ПЕТРОВИЧ"}, Details: []string{"Переводы через СБП."}},
		{Date: "2026-12-12", Booked: "2026-12-13", Amount: -45010, Details: []string{"Оплата товаров и услуг.", "MAGNIT MM CENTR.", "РОССИЯ. Moskva.", "991000000001."}},
		{Date: "2026-12-13", Amount: -3000, Desc: []string{"ПЕТРОВ ПЁТР", "ПЕТРОВИЧ"}, Details: []string{"Переводы через СБП."}},
	}}
	PetrovHalva = Statement{Holder: "Петров Пётр Петрович", Account: "40817810000000000003", To: "2026-12-16", Opening: 150, Txs: []Tx{
		{Date: "2026-12-13", Time: "11:33", Amount: 3000, Desc: []string{"Поступление", "перевода СБП от", "Пётр Петрович П,", "БАНК ВТБ (ПАО)"}},
		{Date: "2026-12-13", Time: "11:34", Amount: -1520, Desc: []string{"Оплата услуг", "(ВЫВОЗ ТКО)"}},
	}}
)
