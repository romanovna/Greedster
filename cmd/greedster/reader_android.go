package main

// #cgo LDFLAGS: -ldl -landroid
// #include <android/asset_manager_jni.h>
// #include <dlfcn.h>
// #include <onnxruntime_c_api.h>
// #include <stdlib.h>
// static AAsset *openAsset(uintptr_t e, uintptr_t activity, const char *path) {
// 	JNIEnv *env = (JNIEnv *)e;
// 	jclass c = (*env)->GetObjectClass(env, (jobject)activity);
// 	jobject assets = (*env)->CallObjectMethod(env, (jobject)activity, (*env)->GetMethodID(env, c, "getAssets", "()Landroid/content/res/AssetManager;"));
// 	AAsset *file = AAssetManager_open(AAssetManager_fromJava(env, assets), path, AASSET_MODE_BUFFER);
// 	(*env)->DeleteLocalRef(env, assets);
// 	(*env)->DeleteLocalRef(env, c);
// 	return file;
// }
// // Loaded only now: 18 MB for whoever scans a receipt.
// static const OrtApi *engine(void) {
// 	void *library = dlopen("libonnxruntime.so", RTLD_NOW);
// 	const OrtApiBase *(*base)(void) = library ? dlsym(library, "OrtGetApiBase") : NULL;
// 	return base ? base()->GetApi(ORT_API_VERSION) : NULL;
// }
// static OrtStatus *load(const OrtApi *ort, const void *model, size_t size, int threads, OrtSession **network) {
// 	OrtEnv *env = NULL; // one for all, and for good
// 	OrtSessionOptions *options = NULL;
// 	OrtStatus *bad = ort->CreateEnv(ORT_LOGGING_LEVEL_ERROR, "receipt", &env);
// 	if (!bad) bad = ort->CreateSessionOptions(&options);
// 	if (!bad) bad = ort->SetIntraOpNumThreads(options, threads);
// 	if (!bad) bad = ort->DisableCpuMemArena(options); // its memory would stay with the app for good, 150 MB after one scan, and reading is no faster with it
// 	if (!bad) bad = ort->CreateSessionFromArray(env, model, size, options, network);
// 	ort->ReleaseSessionOptions(options);
// 	return bad;
// }
// // One call for all of a run, as the tensor made of input points at Go's memory. The caller releases *output.
// static OrtStatus *run(const OrtApi *ort, OrtSession *network, float *input, int64_t h, int64_t w, OrtValue **output, float **data, size_t *count) {
// 	const char *in = "x", *out = "fetch_name_0"; // in every one of the networks
// 	const int64_t planes[] = {1, 3, h, w};
// 	OrtMemoryInfo *memory = NULL;
// 	OrtValue *picture = NULL;
// 	OrtTensorTypeAndShapeInfo *info = NULL;
// 	OrtStatus *bad = ort->CreateCpuMemoryInfo(OrtDeviceAllocator, OrtMemTypeDefault, &memory);
// 	if (!bad) bad = ort->CreateTensorWithDataAsOrtValue(memory, input, 3 * h * w * sizeof(float), planes, 4, ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT, &picture);
// 	if (!bad) bad = ort->Run(network, NULL, &in, (const OrtValue *const *)&picture, 1, &out, 1, output);
// 	if (!bad) bad = ort->GetTensorMutableData(*output, (void **)data);
// 	if (!bad) bad = ort->GetTensorTypeAndShape(*output, &info);
// 	if (!bad) bad = ort->GetTensorShapeElementCount(info, count);
// 	ort->ReleaseTensorTypeAndShapeInfo(info);
// 	ort->ReleaseValue(picture);
// 	ort->ReleaseMemoryInfo(memory);
// 	return bad;
// }
// static const char *why(const OrtApi *ort, const OrtStatus *bad) { return ort->GetErrorMessage(bad); }
// static void releaseStatus(const OrtApi *ort, OrtStatus *bad) { ort->ReleaseStatus(bad); }
// static void releaseValue(const OrtApi *ort, OrtValue *value) { ort->ReleaseValue(value); }
import "C"

import (
	"errors"
	"fmt"
	"image"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"

	"greedster/internal/receipt"
)

// printReader loads the networks when first asked, which takes as long as a picture. nil if this phone cannot run them: the
// scanner goes on with QR codes.
var printReader = sync.OnceValue(func() *receipt.Reader {
	r, err := newReader()
	if err != nil {
		fyne.LogError("Failed to load what reads receipts", err)
	}
	return r
})

var reading sync.Mutex // a scan just closed may be at its last picture when the next one starts

// readPrint reads one more picture of the receipt; true once two agree on what it says.
func readPrint(s *receipt.Scan, picture *image.Gray) bool {
	r := printReader()
	if r == nil {
		return false
	}
	reading.Lock()
	defer reading.Unlock()
	agreed, err := s.Read(r, picture, time.Now().Format(time.DateOnly))
	if err != nil {
		fyne.LogError("Failed to read the print of a receipt", err)
	}
	return agreed
}

func newReader() (*receipt.Reader, error) {
	ort := C.engine()
	if ort == nil {
		return nil, errors.New("no ONNX Runtime: " + C.GoString(C.dlerror()))
	}
	find, err := network(ort, "find", min(4, runtime.NumCPU()))
	if err != nil {
		return nil, err
	}
	r := &receipt.Reader{Find: find}
	for _, own := range []struct{ name, words string }{{"cyrillic", `\p{Cyrillic}{5}`}, {"thai", `\p{Thai}{5}`}} {
		read, err := network(ort, own.name, 1) // the reader runs it on several lines at once
		if err != nil {
			return nil, err
		}
		letters, err := asset(own.name + ".txt")
		if err != nil {
			return nil, err
		}
		r.Scripts = append(r.Scripts, receipt.Script{Read: read, Letters: strings.Split(strings.TrimSuffix(string(letters), "\n"), "\n"), Own: regexp.MustCompile(own.words)})
	}
	return r, nil
}

// asset reads a file that packaging/android/build.sh puts into the APK: a network, or the letters whose numbers it answers with,
// one in a line.
func asset(name string) ([]byte, error) {
	path := C.CString("receipt/" + name)
	defer C.free(unsafe.Pointer(path))
	var data []byte
	if err := onActivity(func(a *driver.AndroidContext) C.jboolean {
		file := C.openAsset(C.uintptr_t(a.Env), C.uintptr_t(a.Ctx), path)
		if file == nil {
			return 0
		}
		defer C.AAsset_close(file)
		content := C.AAsset_getBuffer(file)
		if content == nil {
			return 0
		}
		data = C.GoBytes(content, C.int(C.AAsset_getLength(file)))
		return 1
	}); err != nil {
		return nil, fmt.Errorf("%s in the APK: %w", name, err)
	}
	return data, nil
}

func network(ort *C.OrtApi, name string, threads int) (receipt.Network, error) {
	model, err := asset(name + ".onnx")
	if err != nil {
		return nil, err
	}
	failure := func(bad *C.OrtStatus) error {
		if bad == nil {
			return nil
		}
		defer C.releaseStatus(ort, bad)
		return errors.New(name + ".onnx: " + C.GoString(C.why(ort, bad)))
	}
	var n *C.OrtSession
	if err := failure(C.load(ort, unsafe.Pointer(&model[0]), C.size_t(len(model)), C.int(threads), &n)); err != nil {
		return nil, err
	}
	return func(input []float32, h, w int) ([]float32, error) {
		var output *C.OrtValue
		var data *C.float
		var count C.size_t
		bad := C.run(ort, n, (*C.float)(&input[0]), C.int64_t(h), C.int64_t(w), &output, &data, &count)
		defer C.releaseValue(ort, output)
		if err := failure(bad); err != nil {
			return nil, err
		}
		return append([]float32(nil), unsafe.Slice((*float32)(data), count)...), nil
	}, nil
}
