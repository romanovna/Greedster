// The uninstaller's question about the data, run by msiexec's JScript host (greedster.wxs puts it in the MSI's Binary table).
// GreedsterData is set by the MSI: %APPDATA%\fyne\<app ID>, where Greedster keeps device.db, the ledgers and their backups.

function russian() {
  return (Session.Property("UserLanguageID") & 1023) == 25;
}

function say(type, text) {
  var r = Session.Installer.CreateRecord(0);
  r.StringData(0) = text;
  return Session.Message(type, r);
}

function AskKeepData() {
  var dir = Session.Property("GreedsterData");
  if (!new ActiveXObject("Scripting.FileSystemObject").FolderExists(dir)) return 1;
  // msiMessageTypeUser | MB_YESNO | MB_ICONQUESTION; a silent uninstall gets 0 and keeps the data, 7 is No
  var answer = say(0x03000024, russian()
    ? "\u041e\u0441\u0442\u0430\u0432\u0438\u0442\u044c \u0432\u0430\u0448\u0438 \u0437\u0430\u043f\u0438\u0441\u0438 Greedster \u043d\u0430 \u044d\u0442\u043e\u043c \u043a\u043e\u043c\u043f\u044c\u044e\u0442\u0435\u0440\u0435?\n\n\u00ab\u041d\u0435\u0442\u00bb \u0443\u0434\u0430\u043b\u0438\u0442 \u0438\u0445 \u0432\u043c\u0435\u0441\u0442\u0435 \u0441 \u043a\u043e\u0434\u0430\u043c\u0438 \u0441\u0435\u043c\u0435\u0439 \u0438 \u043a\u043e\u043f\u0438\u044f\u043c\u0438. \u041d\u0430 \u0434\u0440\u0443\u0433\u0438\u0445 \u0443\u0441\u0442\u0440\u043e\u0439\u0441\u0442\u0432\u0430\u0445 \u0441\u0435\u043c\u044c\u0438 \u0437\u0430\u043f\u0438\u0441\u0438 \u043e\u0441\u0442\u0430\u043d\u0443\u0442\u0441\u044f."
    : "Keep your Greedster entries on this computer?\n\n\"No\" deletes them with the family codes and backups. Other family devices keep their entries.");
  if (answer == 7) Session.Property("GreedsterForget") = dir;
  return 1;
}

function ForgetData() {
  var dir = Session.Property("GreedsterForget");
  try {
    new ActiveXObject("Scripting.FileSystemObject").DeleteFolder(dir, true);
  } catch (e) {
    // msiMessageTypeWarning | MB_OK | MB_ICONWARNING; the app is uninstalled either way
    say(0x02000030, (russian()
      ? "\u041d\u0435 \u0443\u0434\u0430\u043b\u043e\u0441\u044c \u0443\u0434\u0430\u043b\u0438\u0442\u044c \u043f\u0430\u043f\u043a\u0443 \u0441 \u0437\u0430\u043f\u0438\u0441\u044f\u043c\u0438. \u0423\u0434\u0430\u043b\u0438\u0442\u0435 \u0435\u0451 \u0441\u0430\u043c\u0438: "
      : "Could not delete the folder with the entries. Delete it yourself: ") + dir);
  }
  return 1;
}
