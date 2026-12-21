package core

import (
	"errors"
	"strings"
	"testing"
)

func hexToken() string {
	return strings.Repeat("ab", 32)
}

func TestValidatePushTokenRegister(t *testing.T) {
	sandbox := PushAPNSEnvironmentSandbox
	if err := ValidatePushTokenRegister(PushTokenRegisterInput{
		DeviceID:  "device_1",
		ExpoToken: "ExponentPushToken[xxx]",
		Platform:  PushPlatformAndroid,
	}); err != nil {
		t.Fatalf("valid lobehub registration err = %v", err)
	}
	if err := ValidatePushTokenRegister(PushTokenRegisterInput{
		DeviceID:        "device_1",
		ExpoToken:       hexToken(),
		Platform:        PushPlatformIOS,
		App:             PushAppLobot,
		APNSEnvironment: &sandbox,
	}); err != nil {
		t.Fatalf("valid lobot registration err = %v", err)
	}

	cases := []struct {
		name  string
		input PushTokenRegisterInput
		want  error
	}{
		{"missing device", PushTokenRegisterInput{ExpoToken: "t", Platform: PushPlatformIOS}, ErrPushDeviceIDRequired},
		{"missing expo", PushTokenRegisterInput{DeviceID: "d", Platform: PushPlatformIOS}, ErrPushExpoTokenRequired},
		{"bad platform", PushTokenRegisterInput{DeviceID: "d", ExpoToken: "t", Platform: "web"}, ErrPushPlatformInvalid},
		{"bad app", PushTokenRegisterInput{DeviceID: "d", ExpoToken: "t", Platform: PushPlatformIOS, App: "other"}, ErrPushAppInvalid},
		{"bad apns", func() PushTokenRegisterInput {
			bad := "staging"
			return PushTokenRegisterInput{DeviceID: "d", ExpoToken: "t", Platform: PushPlatformIOS, APNSEnvironment: &bad}
		}(), ErrPushAPNSEnvironmentInvalid},
		{"empty live activity", func() PushTokenRegisterInput {
			empty := ""
			return PushTokenRegisterInput{DeviceID: "d", ExpoToken: "t", Platform: PushPlatformIOS, LiveActivityPushToStartToken: &empty}
		}(), ErrPushLiveActivityTokenInvalid},
		{"lobot non-ios", PushTokenRegisterInput{DeviceID: "d", ExpoToken: hexToken(), Platform: PushPlatformAndroid, App: PushAppLobot, APNSEnvironment: &sandbox}, ErrPushLobotInvalid},
		{"lobot missing apns", PushTokenRegisterInput{DeviceID: "d", ExpoToken: hexToken(), Platform: PushPlatformIOS, App: PushAppLobot}, ErrPushLobotInvalid},
		{"lobot bad token", PushTokenRegisterInput{DeviceID: "d", ExpoToken: "short", Platform: PushPlatformIOS, App: PushAppLobot, APNSEnvironment: &sandbox}, ErrPushLobotInvalid},
	}
	for _, tc := range cases {
		if err := ValidatePushTokenRegister(tc.input); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if got := NormalizePushApp(""); got != PushAppLobeHub {
		t.Fatalf("NormalizePushApp(\"\") = %q", got)
	}
}
