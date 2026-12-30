package main

// #include <jni.h>
// #include <stdlib.h>
// // Both are GoNativeActivity's, from packaging/android/back.patch; false if the activity has none.
// static jboolean askOwner(uintptr_t e, uintptr_t activity, int question, const char *title) {
// 	JNIEnv *env = (JNIEnv *)e;
// 	jclass c = (*env)->GetObjectClass(env, (jobject)activity);
// 	jmethodID m = (*env)->GetStaticMethodID(env, c, "askOwner", "(ILjava/lang/String;)V");
// 	if (m) {
// 		jstring t = (*env)->NewStringUTF(env, title);
// 		(*env)->CallStaticVoidMethod(env, c, m, (jint)question, t);
// 		(*env)->DeleteLocalRef(env, t);
// 	}
// 	jboolean bad = (*env)->ExceptionCheck(env);
// 	(*env)->ExceptionClear(env);
// 	(*env)->DeleteLocalRef(env, c);
// 	return !bad;
// }
// static jboolean hideInRecents(uintptr_t e, uintptr_t activity, jboolean hide) {
// 	JNIEnv *env = (JNIEnv *)e;
// 	jclass c = (*env)->GetObjectClass(env, (jobject)activity);
// 	jmethodID m = (*env)->GetStaticMethodID(env, c, "hideInRecents", "(Z)V");
// 	if (m) (*env)->CallStaticVoidMethod(env, c, m, hide);
// 	jboolean bad = (*env)->ExceptionCheck(env);
// 	(*env)->ExceptionClear(env);
// 	(*env)->DeleteLocalRef(env, c);
// 	return !bad;
// }
import "C"

import (
	"errors"
	"sync/atomic"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"

	"greedster/internal/ui"
)

type question struct {
	number C.jint
	answer func(ui.Owner)
}

// asked is the last question; Java's threads read it. Android closes one still open for the next, and says so as an
// answer, which must not pass for that of the next.
var asked atomic.Pointer[question]

func init() {
	ui.AskOwner = func(title string, answer func(ui.Owner)) {
		q := &question{1, answer}
		if last := asked.Load(); last != nil {
			q.number = last.number + 1
		}
		asked.Store(q)
		t := C.CString(title)
		defer C.free(unsafe.Pointer(t))
		if err := onActivity(func(a *driver.AndroidContext) C.jboolean {
			return C.askOwner(C.uintptr_t(a.Env), C.uintptr_t(a.Ctx), C.int(q.number), t)
		}); err != nil {
			fyne.LogError("Failed to ask for the phone's owner", err)
			answer(ui.NotOwner)
		}
	}
	ui.HideInRecents = func(hide bool) {
		var h C.jboolean
		if hide {
			h = 1
		}
		if err := onActivity(func(a *driver.AndroidContext) C.jboolean {
			return C.hideInRecents(C.uintptr_t(a.Env), C.uintptr_t(a.Ctx), h)
		}); err != nil {
			fyne.LogError("Failed to change the picture in the list of recent apps", err)
		}
	}
}

func onActivity(call func(*driver.AndroidContext) C.jboolean) error {
	return driver.RunNative(func(ctx any) error {
		if call(ctx.(*driver.AndroidContext)) == 0 {
			return errors.New("the activity cannot do it")
		}
		return nil
	})
}

//export Java_org_golang_app_Owner_answered
func Java_org_golang_app_Owner_answered(env *C.JNIEnv, class C.jclass, number, owner C.jint) {
	if q := asked.Load(); q.number == number {
		q.answer(ui.Owner(owner))
	}
}
