package core

import (
	"errors"
	"regexp"
	"unicode/utf8"
)

const (
	// PushAppLobeHub is the default push app (`lobehub`).
	PushAppLobeHub = "lobehub"
	// PushAppLobot is the Lobot app (`lobot`).
	PushAppLobot = "lobot"

	// PushPlatformIOS is the iOS platform.
	PushPlatformIOS = "ios"
	// PushPlatformAndroid is the Android platform.
	PushPlatformAndroid = "android"

	// PushAPNSEnvironmentSandbox is the APNs sandbox environment.
	PushAPNSEnvironmentSandbox = "sandbox"
	// PushAPNSEnvironmentProduction is the APNs production environment.
	PushAPNSEnvironmentProduction = "production"

	// PushLiveActivityTokenMaxLength mirrors the zod max(512) for the ActivityKit
	// push-to-start token.
	PushLiveActivityTokenMaxLength = 512
)

// Sentinel validation errors for push token registration.
var (
	ErrPushDeviceIDRequired         = errors.New("deviceId is required")
	ErrPushExpoTokenRequired        = errors.New("expoToken is required")
	ErrPushPlatformInvalid          = errors.New("platform must be ios or android")
	ErrPushAppInvalid               = errors.New("app must be lobehub or lobot")
	ErrPushAPNSEnvironmentInvalid   = errors.New("apnsEnvironment must be sandbox or production")
	ErrPushLiveActivityTokenInvalid = errors.New("liveActivityPushToStartToken must be between 1 and 512 characters")
	ErrPushLobotInvalid             = errors.New("Lobot registers an iOS APNs device token with its apnsEnvironment")
)

// apnsDeviceTokenPattern mirrors `^(?:[\da-f]{2}){32,100}$` with the /i flag:
// 32 to 100 bytes expressed as lowercase or uppercase hex.
var apnsDeviceTokenPattern = regexp.MustCompile(`^(?:[0-9a-fA-F]{2}){32,100}$`)

// PushTokenRegisterInput is the validated push registration input.
type PushTokenRegisterInput struct {
	DeviceID                     string
	ExpoToken                    string
	Platform                     string
	App                          string
	AppVersion                   *string
	Locale                       *string
	APNSEnvironment              *string
	LiveActivityPushToStartToken *string
}

// ValidatePushTokenRegister mirrors the baseline pushToken.register schema,
// including the Lobot refinement and default app.
func ValidatePushTokenRegister(input PushTokenRegisterInput) error {
	if input.DeviceID == "" {
		return ErrPushDeviceIDRequired
	}
	if input.ExpoToken == "" {
		return ErrPushExpoTokenRequired
	}
	if input.Platform != PushPlatformIOS && input.Platform != PushPlatformAndroid {
		return ErrPushPlatformInvalid
	}
	app := input.App
	if app == "" {
		app = PushAppLobeHub
	}
	if app != PushAppLobeHub && app != PushAppLobot {
		return ErrPushAppInvalid
	}
	if input.APNSEnvironment != nil {
		switch *input.APNSEnvironment {
		case PushAPNSEnvironmentSandbox, PushAPNSEnvironmentProduction:
		default:
			return ErrPushAPNSEnvironmentInvalid
		}
	}
	if input.LiveActivityPushToStartToken != nil {
		length := utf8.RuneCountInString(*input.LiveActivityPushToStartToken)
		if length < 1 || length > PushLiveActivityTokenMaxLength {
			return ErrPushLiveActivityTokenInvalid
		}
	}
	if app == PushAppLobot {
		if input.Platform != PushPlatformIOS || input.APNSEnvironment == nil ||
			!apnsDeviceTokenPattern.MatchString(input.ExpoToken) {
			return ErrPushLobotInvalid
		}
	}
	return nil
}

// NormalizePushApp applies the baseline default app when omitted.
func NormalizePushApp(app string) string {
	if app == "" {
		return PushAppLobeHub
	}
	return app
}
