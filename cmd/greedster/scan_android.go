package main

// #include <jni.h>
// #include <stdlib.h>
// // Hands a text to a static method of GoNativeActivity, from packaging/android/back.patch; false if the activity has none.
// static jboolean tell(uintptr_t e, uintptr_t activity, const char *method, const char *text) {
// 	JNIEnv *env = (JNIEnv *)e;
// 	jclass c = (*env)->GetObjectClass(env, (jobject)activity);
// 	jmethodID m = (*env)->GetStaticMethodID(env, c, method, "(Ljava/lang/String;)V");
// 	if (m) {
// 		jstring t = (*env)->NewStringUTF(env, text);
// 		(*env)->CallStaticVoidMethod(env, c, m, t);
// 		(*env)->DeleteLocalRef(env, t);
// 	}
// 	jboolean bad = (*env)->ExceptionCheck(env);
// 	(*env)->ExceptionClear(env);
// 	(*env)->DeleteLocalRef(env, c);
// 	return !bad;
// }
// static const char *chars(JNIEnv *env, jstring s) { return (*env)->GetStringUTFChars(env, s, NULL); }
// static void release(JNIEnv *env, jstring s, const char *c) { (*env)->ReleaseStringUTFChars(env, s, c); }
import "C"

import (
	"sync/atomic"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"

	"greedster/internal/ui"
)

type scanning struct {
	read   func(text string) bool
	failed func()
}

// scan is the last one asked for; Java's threads read it.
var scan atomic.Pointer[scanning]

func init() {
	ui.Scan = func(hint string, read func(string) bool, _ func([]string) bool, failed func()) {
		scan.Store(&scanning{read, failed})
		if err := tell("scan", hint); err != nil {
			failed()
		}
	}
	ui.Share = func(text string) {
		if err := tell("share", text); err != nil {
			fyne.LogError("Failed to open the phone's share sheet", err)
		}
	}
}

func tell(method, text string) error {
	m, t := C.CString(method), C.CString(text)
	defer C.free(unsafe.Pointer(m))
	defer C.free(unsafe.Pointer(t))
	return onActivity(func(a *driver.AndroidContext) C.jboolean {
		return C.tell(C.uintptr_t(a.Env), C.uintptr_t(a.Ctx), m, t)
	})
}

//export Java_org_golang_app_ScanActivity_scanned
func Java_org_golang_app_ScanActivity_scanned(env *C.JNIEnv, _ C.jclass, text C.jstring) C.jboolean {
	c := C.chars(env, text)
	defer C.release(env, text, c)
	if scan.Load().read(C.GoString(c)) {
		return 1
	}
	return 0
}

//export Java_org_golang_app_ScanActivity_failed
func Java_org_golang_app_ScanActivity_failed(*C.JNIEnv, C.jclass) { scan.Load().failed() }
