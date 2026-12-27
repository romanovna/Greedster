package main

// #include <jni.h>
// // The activity's own class: on this thread the VM finds only the system's by name.
// static void chooseTheme(uintptr_t e, uintptr_t activity, int clock, int buttons) {
// 	JNIEnv *env = (JNIEnv *)e;
// 	jclass c = (*env)->GetObjectClass(env, (jobject)activity);
// 	jmethodID m = (*env)->GetStaticMethodID(env, c, "chooseTheme", "(II)V");
// 	if (m) (*env)->CallStaticVoidMethod(env, c, m, (jint)clock, (jint)buttons);
// 	(*env)->ExceptionClear(env); // an activity without packaging/android/back.patch has none
// 	(*env)->DeleteLocalRef(env, c);
// }
import "C"

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"

	"greedster/internal/ui"
)

func init() {
	ui.PaintBars = func(clock, buttons string) {
		themes := map[string]C.int{"light": 1, "dark": 2} // else the system's
		err := driver.RunNative(func(ctx any) error {
			a := ctx.(*driver.AndroidContext)
			C.chooseTheme(C.uintptr_t(a.Env), C.uintptr_t(a.Ctx), themes[clock], themes[buttons])
			return nil
		})
		if err != nil {
			fyne.LogError("Failed to colour the system's bars", err)
		}
	}
}
