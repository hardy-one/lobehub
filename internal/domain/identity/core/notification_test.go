package core

import (
	"errors"
	"strings"
	"testing"
)

func TestNotificationValidation(t *testing.T) {
	if err := ValidateNotificationUUID("6b1b2d0e-9f2e-4a52-9f5a-3a5b5f8f2b9c"); err != nil {
		t.Fatalf("valid uuid err = %v", err)
	}
	for _, value := range []string{"", "not-a-uuid", "6b1b2d0e"} {
		if err := ValidateNotificationUUID(value); !errors.Is(err, ErrNotificationIDInvalid) {
			t.Fatalf("ValidateNotificationUUID(%q) = %v", value, err)
		}
	}

	if err := ValidateNotificationCategory("budget"); err != nil {
		t.Fatalf("valid category err = %v", err)
	}
	if err := ValidateNotificationCategory("bad\x00cat"); !errors.Is(err, ErrNotificationCategoryNUL) {
		t.Fatalf("nul category err = %v", err)
	}
	if err := ValidateNotificationCategory(strings.Repeat("c", NotificationMaxCategoryLength+1)); !errors.Is(err, ErrNotificationCategoryTooLong) {
		t.Fatalf("long category err = %v", err)
	}
	if err := ValidateNotificationCreateCategory(""); !errors.Is(err, ErrNotificationCategoryRequired) {
		t.Fatalf("empty create category err = %v", err)
	}

	if limit, err := ValidateNotificationLimit(0); err != nil || limit != NotificationDefaultPageSize {
		t.Fatalf("default limit = %d, %v", limit, err)
	}
	if limit, err := ValidateNotificationLimit(50); err != nil || limit != 50 {
		t.Fatalf("max limit = %d, %v", limit, err)
	}
	for _, limit := range []int{-1, 51} {
		if _, err := ValidateNotificationLimit(limit); !errors.Is(err, ErrNotificationLimitInvalid) {
			t.Fatalf("limit %d err = %v", limit, err)
		}
	}

	if err := ValidateNotificationIDList([]string{"6b1b2d0e-9f2e-4a52-9f5a-3a5b5f8f2b9c"}); err != nil {
		t.Fatalf("valid id list err = %v", err)
	}
	if err := ValidateNotificationIDList(nil); !errors.Is(err, ErrNotificationIDsInvalid) {
		t.Fatalf("empty id list err = %v", err)
	}
	if err := ValidateNotificationIDList([]string{"bad"}); !errors.Is(err, ErrNotificationIDsInvalid) {
		t.Fatalf("bad id list err = %v", err)
	}
	tooMany := make([]string, NotificationMaxMarkReadIDs+1)
	for i := range tooMany {
		tooMany[i] = "6b1b2d0e-9f2e-4a52-9f5a-3a5b5f8f2b9c"
	}
	if err := ValidateNotificationIDList(tooMany); !errors.Is(err, ErrNotificationIDsInvalid) {
		t.Fatalf("too many id list err = %v", err)
	}

	for _, channel := range []string{"inbox", "email", "push", "im"} {
		if !IsValidNotificationChannel(channel) {
			t.Fatalf("channel %q must be valid", channel)
		}
	}
	if IsValidNotificationChannel("sms") {
		t.Fatal("sms channel must be invalid")
	}
	for _, status := range []string{"pending", "sent", "delivered", "failed"} {
		if !IsValidNotificationStatus(status) {
			t.Fatalf("status %q must be valid", status)
		}
	}
	if IsValidNotificationStatus("queued") {
		t.Fatal("queued status must be invalid")
	}

	if err := ValidateNotificationCreate("budget", "budget_exhausted", "Title", "Content"); err != nil {
		t.Fatalf("valid create err = %v", err)
	}
	for name, input := range map[string][4]string{
		"category": {"", "type", "title", "content"},
		"type":     {"budget", " ", "title", "content"},
		"title":    {"budget", "type", " ", "content"},
		"content":  {"budget", "type", "title", " "},
	} {
		if err := ValidateNotificationCreate(input[0], input[1], input[2], input[3]); err == nil {
			t.Fatalf("%s validation unexpectedly passed", name)
		}
	}

	validID := "6b1b2d0e-9f2e-4a52-9f5a-3a5b5f8f2b9c"
	if err := ValidateNotificationDeliveryCreate(validID, "email", "pending"); err != nil {
		t.Fatalf("valid delivery create err = %v", err)
	}
	if err := ValidateNotificationDeliveryCreate("bad", "email", "pending"); !errors.Is(err, ErrNotificationIDInvalid) {
		t.Fatalf("bad delivery notification id err = %v", err)
	}
	if err := ValidateNotificationDeliveryCreate(validID, "sms", "pending"); !errors.Is(err, ErrNotificationChannelInvalid) {
		t.Fatalf("bad channel err = %v", err)
	}
	if err := ValidateNotificationDeliveryCreate(validID, "email", "queued"); !errors.Is(err, ErrNotificationStatusInvalid) {
		t.Fatalf("bad status err = %v", err)
	}
	if err := ValidateNotificationDeliveryUpdate(validID, "failed"); err != nil {
		t.Fatalf("valid delivery update err = %v", err)
	}
	if err := ValidateNotificationDeliveryUpdate("bad", "sent"); !errors.Is(err, ErrNotificationIDInvalid) {
		t.Fatalf("bad delivery update id err = %v", err)
	}
	if err := ValidateNotificationDeliveryUpdate(validID, ""); !errors.Is(err, ErrNotificationStatusInvalid) {
		t.Fatalf("empty delivery status err = %v", err)
	}
}
