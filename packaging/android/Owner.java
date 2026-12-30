package org.golang.app;

import android.app.Activity;
import android.app.KeyguardManager;
import android.hardware.biometrics.BiometricManager.Authenticators;
import android.hardware.biometrics.BiometricPrompt;
import android.os.Build;
import android.os.CancellationSignal;
import android.view.WindowManager.LayoutParams;

// Has the phone tell whether its owner holds it, by finger, face or the phone's own PIN, pattern or password.
final class Owner {
    private static final int NOT_OWNER = 0, IS_OWNER = 1, NO_LOCK = 2; // as ui.Owner has them

    static final int REQUEST = 3; // of the activity's results; Fyne has 1 and 2 for files

    private static int asked; // the question that waits for such a result, 0 for none: the app may have died meanwhile

    private static native void answered(int question, int owner); // in cmd/greedster/owner_android.go

    static void ask(Activity activity, int question, String title) {
        activity.runOnUiThread(() -> {
            KeyguardManager lock = activity.getSystemService(KeyguardManager.class);
            if (!lock.isDeviceSecure()) {
                answered(question, NO_LOCK);
                return;
            }
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
                // BiometricPrompt of Android 10 never comes to the PIN on a phone without a sensor. This screen always does.
                asked = question;
                activity.startActivityForResult(lock.createConfirmDeviceCredentialIntent(title, null), REQUEST);
                return;
            }
            BiometricPrompt.Builder prompt = new BiometricPrompt.Builder(activity).setTitle(title).setConfirmationRequired(false);
            prompt.setAllowedAuthenticators(Authenticators.BIOMETRIC_WEAK | Authenticators.DEVICE_CREDENTIAL);
            prompt.build().authenticate(new CancellationSignal(), activity.getMainExecutor(), new BiometricPrompt.AuthenticationCallback() {
                @Override
                public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
                    answered(question, IS_OWNER);
                }

                @Override
                public void onAuthenticationError(int code, CharSequence why) { // closed too; a finger not known is no error, the phone goes on asking
                    answered(question, NOT_OWNER);
                }
            });
        });
    }

    static void answered(boolean owner) {
        if (asked != 0) {
            answered(asked, owner ? IS_OWNER : NOT_OWNER);
            asked = 0;
        }
    }

    static boolean hidden; // as last asked; an activity starts without it, and the app opened over itself gets a new one

    // Keeps the app's picture out of the list of recent apps. Before Android 13 that takes the person's screenshots of it too.
    static void hideInRecents(Activity activity, boolean hide) {
        activity.runOnUiThread(() -> {
            hidden = hide;
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                activity.setRecentsScreenshotEnabled(!hide);
            } else {
                activity.getWindow().setFlags(hide ? LayoutParams.FLAG_SECURE : 0, LayoutParams.FLAG_SECURE);
            }
        });
    }
}
