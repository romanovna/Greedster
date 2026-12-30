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
// static jsize length(JNIEnv *env, jbyteArray a) { return (*env)->GetArrayLength(env, a); }
// static void copyOut(JNIEnv *env, jbyteArray a, jsize n, void *to) { (*env)->GetByteArrayRegion(env, a, 0, n, to); }
// static jbyteArray copyIn(JNIEnv *env, const void *from, jsize n) {
// 	jbyteArray a = (*env)->NewByteArray(env, n);
// 	if (a) (*env)->SetByteArrayRegion(env, a, 0, n, from);
// 	return a;
// }
import "C"

import (
	"image"
	"strings"
	"sync/atomic"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"

	"greedster/internal/ui"
)

type scanning struct {
	read   func(code string) bool
	lines  func(lines []string) bool
	failed func()
}

// scan is the last one asked for; Java's threads read it.
var scan atomic.Pointer[scanning]

func init() {
	ui.Scan = func(hint string, read func(string) bool, lines func([]string) bool, failed func()) {
		scan.Store(&scanning{read, lines, failed})
		method := "scan"
		if lines != nil {
			method = "scanReceipt"
			go readPrint(nil) // while the camera opens
		}
		if err := tell(method, hint); err != nil {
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

// The print goes by way of Java, which alone knows whether the scanner is still open by the time it is read. As bytes: Java
// writes some letters in a UTF-8 of its own.
//
//export Java_org_golang_app_ScanActivity_print
func Java_org_golang_app_ScanActivity_print(env *C.JNIEnv, _ C.jclass, grey C.jbyteArray, stride, w, h, turn C.jint) C.jbyteArray {
	print := strings.Join(readPrint(upright(goBytes(env, grey), int(stride), int(w), int(h), int(turn))), "\n")
	if print == "" {
		return 0
	}
	return C.copyIn(env, unsafe.Pointer(unsafe.StringData(print)), C.jsize(len(print)))
}

//export Java_org_golang_app_ScanActivity_printed
func Java_org_golang_app_ScanActivity_printed(env *C.JNIEnv, _ C.jclass, print C.jbyteArray) C.jboolean {
	if scan.Load().lines(strings.Split(string(goBytes(env, print)), "\n")) {
		return 1
	}
	return 0
}

func goBytes(env *C.JNIEnv, a C.jbyteArray) []byte {
	b := make([]byte, C.length(env, a))
	C.copyOut(env, a, C.jsize(len(b)), unsafe.Pointer(unsafe.SliceData(b)))
	return b
}

// upright is the camera's frame of w by h, each line stride bytes long, turned clockwise by so many quarters.
func upright(frame []byte, stride, w, h, quarters int) *image.Gray {
	first, right, down := 0, 1, stride // where the picture's first pixel is in the frame, and how far the next ones are
	switch quarters {
	case 1:
		first, right, down = (h-1)*stride, -stride, 1
	case 2:
		first, right, down = (h-1)*stride+w-1, -1, -stride
	case 3:
		first, right, down = w-1, stride, -1
	}
	if quarters%2 == 1 {
		w, h = h, w
	}
	p := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		at := first + y*down
		for i := y * w; i < (y+1)*w; i++ {
			p.Pix[i] = frame[at]
			at += right
		}
	}
	return p
}

//export Java_org_golang_app_ScanActivity_failed
func Java_org_golang_app_ScanActivity_failed(*C.JNIEnv, C.jclass) { scan.Load().failed() }
