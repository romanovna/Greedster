package org.golang.app;

import android.Manifest;
import android.app.Activity;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.ImageFormat;
import android.graphics.drawable.GradientDrawable;
import android.hardware.camera2.CameraAccessException;
import android.hardware.camera2.CameraCaptureSession;
import android.hardware.camera2.CameraCharacteristics;
import android.hardware.camera2.CameraDevice;
import android.hardware.camera2.CameraManager;
import android.hardware.camera2.CaptureRequest;
import android.hardware.camera2.params.OutputConfiguration;
import android.hardware.camera2.params.SessionConfiguration;
import android.media.Image;
import android.media.ImageReader;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.util.Size;
import android.view.Gravity;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;
import android.view.animation.Animation;
import android.view.animation.TranslateAnimation;
import android.widget.FrameLayout;
import android.widget.TextView;
import com.google.zxing.BinaryBitmap;
import com.google.zxing.DecodeHintType;
import com.google.zxing.PlanarYUVLuminanceSource;
import com.google.zxing.ReaderException;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import java.util.Arrays;
import java.util.Collections;
import java.util.function.BooleanSupplier;

// Shows what the back camera sees until the app takes the text of a QR code in it or, if it asks for print too, has read a
// receipt. No frame leaves the phone's memory.
// It closes as soon as it is off the screen, so Android never brings it back without the app under it.
public class ScanActivity extends Activity implements SurfaceHolder.Callback {
    // The picture on the screen, along the phone's long side. Android has every camera offer this size.
    private static final int LONG = 1280, SHORT = 720;
    // The frames to read print from, the best first: a receipt has up to 48 letters in a line, and people hold all of it in view.
    private static final Size[] FINE = {new Size(3840, 2160), new Size(1920, 1080)};

    // All are in cmd/greedster/scan_android.go.
    private static native boolean scanned(String text); // whether the app takes it
    private static native String print(byte[] grey, int stride, int width, int height, int quarters); // the hint to show next, null once the receipt is read
    private static native void printed(); // hands it to the app, once it is sure that the scanner is still open
    private static native void failed(); // the camera cannot be used

    private volatile SurfaceHolder screen; // null while there is nothing to show the picture on
    private TextView hint;
    private View sweep; // goes up and down the picture while frames are read, or nobody could tell that from a scanner that hangs
    private CameraDevice camera;
    private ImageReader frames;
    private int tilt; // of the camera in the phone, in quarters of a turn
    // Off the main thread, and apart: a code takes tens of milliseconds, print up to two seconds, and a receipt's code is exact.
    private Handler codes, prints;
    private volatile boolean decoding, reading; // a frame
    private volatile boolean taken; // the app has what it asked for
    private byte[] spare; // for the next frame that is only searched for a code: 8 MB of garbage 20 times a second would slow all the rest

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        codes = apart("codes");
        prints = apart("prints");

        SurfaceView picture = new SurfaceView(this) {
            // Covers the screen and keeps the picture's shape, so one way it goes past the edges.
            @Override
            protected void onMeasure(int width, int height) {
                int w = MeasureSpec.getSize(width), h = MeasureSpec.getSize(height);
                int across = Math.max(Math.min(w, h), Math.max(w, h) * SHORT / LONG), along = across * LONG / SHORT;
                setMeasuredDimension(w < h ? across : along, w < h ? along : across);
            }
        };
        picture.getHolder().setFixedSize(LONG, SHORT);
        picture.getHolder().addCallback(this);

        float dp = getResources().getDisplayMetrics().density;
        hint = new TextView(this);
        hint.setText(getIntent().getStringExtra("hint"));
        hint.setTextColor(Color.WHITE);
        hint.setTextSize(18);
        hint.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        hint.setGravity(Gravity.CENTER);
        hint.setBackgroundColor(0xB0000000);
        int pad = (int) (16 * dp);
        hint.setPadding(pad, pad, pad, pad);

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        root.addView(picture, new FrameLayout.LayoutParams(-1, -1, Gravity.CENTER));
        sweep = new View(this);
        sweep.setBackground(new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, new int[] {0x005C7CFA, 0xFF5C7CFA, 0x005C7CFA}));
        sweep.setVisibility(View.INVISIBLE);
        FrameLayout over = new FrameLayout(this);
        over.setWillNotDraw(false); // or Android takes the place over the camera's picture for empty and never shows what moves there
        over.addView(sweep, new FrameLayout.LayoutParams(-1, (int) (12 * dp)));
        root.addView(over);
        FrameLayout.LayoutParams low = new FrameLayout.LayoutParams(-1, -2, Gravity.BOTTOM);
        low.bottomMargin = (int) (72 * dp); // above the system's buttons
        root.addView(hint, low);
        setContentView(root);

        if (state == null && !allowed()) { // turned while Android asks, it gets the first answer; a second question is refused at once
            requestPermissions(new String[] {Manifest.permission.CAMERA}, 0);
        }
    }

    private static Handler apart(String name) {
        HandlerThread thread = new HandlerThread(name);
        thread.start();
        return new Handler(thread.getLooper());
    }

    private boolean allowed() {
        return checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED;
    }

    @Override
    public void onRequestPermissionsResult(int request, String[] permissions, int[] results) {
        if (allowed()) {
            open();
        } else {
            fail();
        }
    }

    @Override
    public void surfaceCreated(SurfaceHolder holder) {
        screen = holder;
        open();
    }

    @Override
    public void surfaceChanged(SurfaceHolder holder, int format, int width, int height) {}

    @Override
    public void surfaceDestroyed(SurfaceHolder holder) {
        screen = null;
        if (camera != null) {
            camera.close();
            camera = null;
        }
        if (frames != null) {
            frames.close();
            frames = null;
        }
    }

    @Override
    protected void onStop() {
        super.onStop();
        if (!isChangingConfigurations()) {
            finish();
        }
    }

    @Override
    protected void onDestroy() {
        super.onDestroy();
        codes.getLooper().quitSafely();
        prints.getLooper().quitSafely();
    }

    private void fail() {
        if (!isFinishing()) {
            failed();
            finish();
        }
    }

    // Needs both the permission and the surface, and runs once the later of them is there.
    private void open() {
        if (screen == null || !allowed()) {
            return;
        }
        try {
            CameraManager cameras = getSystemService(CameraManager.class);
            String back = null;
            for (String id : cameras.getCameraIdList()) {
                Integer facing = cameras.getCameraCharacteristics(id).get(CameraCharacteristics.LENS_FACING);
                if (back == null && facing != null && facing == CameraCharacteristics.LENS_FACING_BACK) {
                    back = id; // the first is the main one
                }
            }
            if (back == null) {
                fail();
                return;
            }
            CameraCharacteristics features = cameras.getCameraCharacteristics(back);
            Integer degrees = features.get(CameraCharacteristics.SENSOR_ORIENTATION);
            tilt = degrees == null ? 0 : degrees / 90;
            Size size = frame(features);
            frames = ImageReader.newInstance(size.getWidth(), size.getHeight(), ImageFormat.YUV_420_888, 2);
            frames.setOnImageAvailableListener(this::arrived, null);
            cameras.openCamera(back, new CameraDevice.StateCallback() {
                @Override
                public void onOpened(CameraDevice opened) {
                    if (screen == null) { // left while it was opening
                        opened.close();
                        return;
                    }
                    camera = opened;
                    show();
                }

                @Override
                public void onDisconnected(CameraDevice lost) { // another app took it
                    lost.close();
                    fail();
                }

                @Override
                public void onError(CameraDevice broken, int error) {
                    broken.close();
                    fail();
                }
            }, null);
        } catch (CameraAccessException | RuntimeException e) {
            fail();
        }
    }

    private Size frame(CameraCharacteristics features) {
        Integer level = features.get(CameraCharacteristics.INFO_SUPPORTED_HARDWARE_LEVEL);
        boolean able = level != null && (level == CameraCharacteristics.INFO_SUPPORTED_HARDWARE_LEVEL_FULL
                || level == CameraCharacteristics.INFO_SUPPORTED_HARDWARE_LEVEL_3); // to give any size along with the picture on the screen
        boolean poor = level != null && level == CameraCharacteristics.INFO_SUPPORTED_HARDWARE_LEVEL_LEGACY; // may refuse more than the screen's own size
        if (getIntent().getBooleanExtra("print", false) && !poor) {
            Size[] offered = features.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP).getOutputSizes(ImageFormat.YUV_420_888);
            for (Size size : FINE) {
                if ((able || size.getHeight() <= 1080) && Arrays.asList(offered).contains(size)) {
                    return size;
                }
            }
        }
        return new Size(LONG, SHORT);
    }

    private void show() {
        try {
            camera.createCaptureSession(new SessionConfiguration(SessionConfiguration.SESSION_REGULAR,
                    Arrays.asList(new OutputConfiguration(screen.getSurface()), new OutputConfiguration(frames.getSurface())),
                    getMainExecutor(), new CameraCaptureSession.StateCallback() {
                @Override
                public void onConfigured(CameraCaptureSession session) {
                    if (screen == null) {
                        return;
                    }
                    try {
                        CaptureRequest.Builder request = camera.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW);
                        request.addTarget(screen.getSurface());
                        request.addTarget(frames.getSurface());
                        request.set(CaptureRequest.CONTROL_AF_MODE, CaptureRequest.CONTROL_AF_MODE_CONTINUOUS_PICTURE);
                        session.setRepeatingRequest(request.build(), null, null);
                        Animation way = new TranslateAnimation(0, 0, 0, 0, Animation.ABSOLUTE, 0, Animation.RELATIVE_TO_PARENT, 1);
                        way.setDuration(1800);
                        way.setRepeatCount(Animation.INFINITE);
                        way.setRepeatMode(Animation.REVERSE);
                        sweep.setVisibility(View.VISIBLE);
                        sweep.startAnimation(way);
                    } catch (CameraAccessException | RuntimeException e) {
                        fail();
                    }
                }

                @Override
                public void onConfigureFailed(CameraCaptureSession session) {
                    fail();
                }
            }));
        } catch (CameraAccessException | RuntimeException e) {
            fail();
        }
    }

    // Frames never wait for the one being read: with a few waiting, the camera stops and so does the picture on the screen.
    private void arrived(ImageReader from) {
        try (Image image = from.acquireLatestImage()) {
            boolean decode = !decoding, read = !reading && getIntent().getBooleanExtra("print", false);
            if (image == null || taken || isFinishing() || !decode && !read) {
                return;
            }
            Image.Plane plane = image.getPlanes()[0]; // its lines may be stored longer than they are
            int stride = plane.getRowStride();
            byte[] grey = read || spare == null ? new byte[plane.getBuffer().remaining()] : spare;
            plane.getBuffer().get(grey);
            int width = image.getWidth(), height = image.getHeight();
            if (!read) {
                spare = grey;
            }
            if (decode) {
                decoding = true;
                codes.post(() -> decode(grey, stride, width, height));
            }
            if (read) {
                reading = true;
                prints.post(() -> read(grey, stride, width, height));
            }
        }
    }

    private void decode(byte[] grey, int stride, int width, int height) {
        try {
            boolean large = height > 1080; // a code needs no more, and takes four times as long there
            BinaryBitmap frame = new BinaryBitmap(new HybridBinarizer(large
                    ? new PlanarYUVLuminanceSource(half(grey, stride, width, height), width / 2, height / 2, 0, 0, width / 2, height / 2, false)
                    : new PlanarYUVLuminanceSource(grey, stride, height, 0, 0, width, height, false)));
            String code = new QRCodeReader().decode(frame, Collections.singletonMap(DecodeHintType.TRY_HARDER, true)).getText();
            finishIf(() -> scanned(code));
        } catch (ReaderException e) {
            // no code in this frame
        }
        decoding = false;
    }

    private void read(byte[] grey, int stride, int width, int height) {
        int turned = getWindowManager().getDefaultDisplay().getRotation(); // the other way
        String next = print(grey, stride, width, height, (tilt - turned + 4) % 4);
        if (next == null) {
            finishIf(() -> {
                printed();
                return true;
            });
        } else {
            runOnUiThread(() -> tell(next));
        }
        reading = false;
    }

    // One at a time, or a receipt whose code and print are read at once would reach the app twice. Whoever goes Back while a
    // frame is being read wants nothing from it.
    private synchronized void finishIf(BooleanSupplier takes) {
        if (!taken && screen != null && !isFinishing() && takes.getAsBoolean()) {
            taken = true;
            runOnUiThread(this::finish);
        }
    }

    private static byte[] half(byte[] grey, int stride, int width, int height) {
        byte[] small = new byte[width / 2 * (height / 2)];
        for (int i = 0, y = 0; y < height / 2; y++) {
            for (int at = 2 * y * stride, end = at + width / 2 * 2; at < end; at += 2) {
                small[i++] = (byte) ((255 & grey[at]) + (255 & grey[at + 1]) + (255 & grey[at + stride]) + (255 & grey[at + stride + 1]) >> 2);
            }
        }
        return small;
    }

    private void tell(String next) {
        if (!next.contentEquals(hint.getText())) { // the same words again would be read aloud again
            hint.setText(next);
        }
    }
}
