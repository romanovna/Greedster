package main

// #cgo LDFLAGS: -ldl
// #include <dlfcn.h>
// #include <onnxruntime_c_api.h>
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
// static OrtStatus *run(const OrtApi *ort, OrtSession *network, float *input, int64_t h, int64_t w, OrtValue **output, float **data, int64_t shape[4], size_t *sides) {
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
// 	if (!bad) bad = ort->GetDimensionsCount(info, sides);
// 	if (!bad) bad = ort->GetDimensions(info, shape, 4);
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
	"embed"
	"errors"
	"image"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"fyne.io/fyne/v2"

	"greedster/internal/receipt"
)

// The networks: find.onnx sees where the text is, the other two read it, each with the letters it knows. git has only the
// letters: packaging/android/build.sh puts the networks beside them.
//
//go:embed models
var models embed.FS

// reader reads the print of receipts.
var reader struct {
	sync.Mutex // a scan just closed may be at its last frame when the next one starts
	*receipt.Reader
	failed bool // the scanner goes on with QR codes
}

// readPrint gives the printed lines of picture, none if this phone cannot read them. Without a picture it only gets ready,
// which takes as long as a frame.
func readPrint(picture *image.Gray) []string {
	reader.Lock()
	defer reader.Unlock()
	if reader.failed {
		return nil
	}
	var lines []string
	var err error
	if reader.Reader == nil {
		reader.Reader, err = newReader()
	}
	if err == nil && picture != nil {
		lines, err = reader.Lines(picture)
	}
	if err != nil {
		reader.failed = true
		fyne.LogError("Failed to read the print of a receipt", err)
	}
	return lines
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
		letters, err := models.ReadFile("models/" + own.name + ".txt")
		if err != nil {
			return nil, err
		}
		r.Scripts = append(r.Scripts, receipt.Script{Read: read, Letters: strings.Split(strings.TrimSuffix(string(letters), "\n"), "\n"), Own: regexp.MustCompile(own.words)})
	}
	return r, nil
}

func network(ort *C.OrtApi, name string, threads int) (receipt.Network, error) {
	model, err := models.ReadFile("models/" + name + ".onnx")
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
	return func(input []float32, h, w int) ([]float32, []int, error) {
		var output *C.OrtValue
		var data *C.float
		var sides [4]C.int64_t
		var count C.size_t
		bad := C.run(ort, n, (*C.float)(&input[0]), C.int64_t(h), C.int64_t(w), &output, &data, &sides[0], &count)
		defer C.releaseValue(ort, output)
		if err := failure(bad); err != nil {
			return nil, nil, err
		}
		size, shape := 1, make([]int, count)
		for i := range shape {
			shape[i] = int(sides[i])
			size *= shape[i]
		}
		return append([]float32(nil), unsafe.Slice((*float32)(data), size)...), shape, nil
	}, nil
}
