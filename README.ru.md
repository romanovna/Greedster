<p align="center"><img src="packaging/Icon.png" width="112" alt="Иконка Greedster: хомяк"></p>

<h1 align="center">Greedster</h1>

<p align="center">Семейный учёт доходов и расходов без сервера и облака.<br>Все записи хранятся на каждом устройстве и синхронизируются по домашней сети.</p>

<p align="center"><a href="https://github.com/romanovna/Greedster/releases/latest"><b>Скачать для Android, Windows и Linux</b></a></p>

<p align="center"><a href="README.md">English</a> | Русский</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/screens-ru-dark.png">
    <img src="docs/images/screens-ru-light.png" alt="Три экрана Greedster: записи за месяц, расходы по категориям и календарь расходов">
  </picture>
</p>

## Что умеет

<table>
  <tr>
    <td width="33%" align="center"><b>Читает чеки</b></td>
    <td width="33%" align="center"><b>Загружает выписки банков</b></td>
    <td width="33%" align="center"><b>Находит любую покупку</b></td>
  </tr>
  <tr>
    <td width="33%" align="center"><img src="docs/images/receipt-ru.png" width="250" alt="Новая запись с суммой и датой из чека"></td>
    <td width="33%" align="center"><img src="docs/images/statement-ru.png" width="250" alt="Вопрос перед загрузкой: 45 операций, из них 38 новых"></td>
    <td width="33%" align="center"><img src="docs/images/search-ru.png" width="250" alt="Поиск бензина за 12 месяцев с графиком"></td>
  </tr>
  <tr>
    <td width="33%" align="center">Наведите камеру телефона на чек, и сумма с датой впишутся сами.</td>
    <td width="33%" align="center">PDF от KBank, Bangkok Bank, банка «Санкт-Петербург», Сбербанка, ВТБ и карты «Халва» Совкомбанка. Узнаёт операции, которые вы уже внесли сами.</td>
    <td width="33%" align="center">Поиск понимает магазины, суммы и даты: «бензин», «больше 10&nbsp;000», «октябрь 2025».</td>
  </tr>
</table>

### Хомяк знает, как идёт месяц

<table>
  <tr>
    <td width="25%" align="center"><img src="docs/images/hamster-minus.svg" width="150" alt="Худой грустный хомяк с одной монетой"></td>
    <td width="25%" align="center"><img src="docs/images/hamster-calm.svg" width="150" alt="Спокойный хомяк с одной монетой"></td>
    <td width="25%" align="center"><img src="docs/images/hamster-norm.svg" width="150" alt="Хомяк подмигивает над горсткой монет"></td>
    <td width="25%" align="center"><img src="docs/images/hamster-plus.svg" width="150" alt="Толстый довольный хомяк на горе монет"></td>
  </tr>
  <tr>
    <td width="25%" align="center">Расходы больше доходов</td>
    <td width="25%" align="center">Почти ничего не отложено</td>
    <td width="25%" align="center">Кое-что отложено</td>
    <td width="25%" align="center">Отложена пятая часть дохода или больше</td>
  </tr>
</table>

### А ещё

- Записи в RUB, USD, EUR, CZK, THB и PHP, итоги в ₽ и $.
- Сравнение с прошлым месяцем и годом, прогноз на конец месяца и динамика за годы.
- Ежемесячные записи, например квартплата, добавляются сами.
- Свои категории и несколько семей на одном устройстве.
- Шифрование: прочитать то, что передают друг другу ваши устройства, можно только с кодом семьи.
- Копия записей каждый день. Удалённые записи можно вернуть.
- На Android можно включить вход по отпечатку или PIN.
- CSV для Excel: и выгрузка, и загрузка.
- Интерфейс на русском и английском, светлая и тёмная тема.

## Начало

Установите Greedster на каждое устройство: [на телефон с Android](docs/guide.ru.md#на-телефоне-с-android) или [на компьютер](docs/guide.ru.md#на-компьютере). Версий для iPhone и Mac нет.

<table>
  <tr>
    <td width="33%" align="center"><b>1. Создайте семью</b></td>
    <td width="33%" align="center"><b>2. Покажите её код</b></td>
    <td width="33%" align="center"><b>3. Подключитесь</b></td>
  </tr>
  <tr>
    <td width="33%" align="center"><img src="docs/images/start-ru.png" width="250" alt="Первый запуск, выбрано «Новая семья»"></td>
    <td width="33%" align="center"><img src="docs/images/code-ru.png" width="250" alt="QR-код семьи"></td>
    <td width="33%" align="center"><img src="docs/images/join-ru.png" width="250" alt="Первый запуск, выбрано «Войти по коду»"></td>
  </tr>
  <tr>
    <td width="33%" align="center">На первом устройстве выберите «Новая семья».</td>
    <td width="33%" align="center">Там же откройте «Настройки» → «Семья «…»» и нажмите значок QR.</td>
    <td width="33%" align="center">На другом телефоне выберите «Войти по коду», нажмите «QR» и наведите камеру на код.</td>
  </tr>
</table>

Потом откройте Greedster на обоих устройствах в одной домашней сети, и записи появятся сами. Компьютер подключается по тому же коду, но без камеры: [как это сделать](docs/guide.ru.md#как-подключить-другое-устройство).

> [!WARNING]
> Новую версию ставьте поверх старой. Не удаляйте старую перед обновлением: записи в ней.
>
> Копии в облаке нет. Подключите к семье второе устройство или [храните файл семьи в другом месте](docs/guide.ru.md#как-не-потерять-записи). Код семьи тоже запишите: без него файл не откроется.

## Руководство

- [На компьютере](docs/guide.ru.md#на-компьютере): установка на Windows и Linux.
- [На телефоне с Android](docs/guide.ru.md#на-телефоне-с-android): установка, обновление, вход по отпечатку, смена телефона.
- [Как подключить другое устройство](docs/guide.ru.md#как-подключить-другое-устройство): телефон или компьютер.
- [На каждый день](docs/guide.ru.md#на-каждый-день): чеки, поиск, ежемесячные записи, валюты, несколько семей.
- [Синхронизация](docs/guide.ru.md#синхронизация): что делать, если устройства не видят друг друга, и как передать записи файлом.
- [Как не потерять записи](docs/guide.ru.md#как-не-потерять-записи): потерянное устройство, ошибки в записях, повреждённая база, выход из семьи.
- [Какие файлы можно загрузить](docs/guide.ru.md#какие-файлы-можно-загрузить): выписки банков, CSV и файлы семьи.

Вопросы задавайте в [Issues](https://github.com/romanovna/Greedster/issues), об ошибках пишите туда же. Issues видят все, поэтому не выкладывайте там код семьи, выписки и свои записи.

Как собрать Greedster и что нужно знать, чтобы его менять: [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md) (на английском).

## Лицензия

© 2026 romanovna. [GNU GPL v3.0 или более поздняя](LICENSE). В приложении есть и чужая работа: модули Go, шрифт Nunito, иконки категорий [Phosphor](https://phosphoricons.com), а на Android ещё и [ZXing](https://github.com/zxing/zxing), который читает QR-коды, и [ONNX Runtime](https://github.com/microsoft/onnxruntime) с моделями [PaddleOCR](https://github.com/PaddlePaddle/PaddleOCR), которые читают текст чеков. Все их лицензии собраны в [internal/ui/licenses.txt](internal/ui/licenses.txt) и есть в самом приложении: «Настройки» → «О программе» → «Лицензии».
