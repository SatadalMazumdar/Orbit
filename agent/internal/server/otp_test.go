// SPDX-License-Identifier: GPL-3.0-or-later

package server

import "testing"

func TestOTPCode(t *testing.T) { // the same cases as web/ui/test/notifs.test.mjs
	for in, want := range map[string]string{
		"Your verification code is 482913":                         "482913",
		"G-482913 is your Google verification code":                "482913",
		"OTP: 1234 valid 5 min":                                    "1234",
		"Your login code: 123 456":                                 "123456",
		"Use 9876-5432 as your sign-in code":                       "98765432",
		"482913 is the OTP for your txn of INR 1,249.00 at SWIGGY": "482913",
		"Your OTP for the payment of Rs. 2500 is 731904":           "731904",
		"Code 4829 expires at 10:42":                               "4829",
		"See you at 7, bring 2 cakes":                              "",
		"Dinner at 1930?":                                          "",
		"Your code is ••••••":                                      "",
		"Verification code 123":                                    "",
		"Call me on +91 98765 43210, code word: pineapple":         "",
		"PIN reset for card ending A1234B":                         "",
		"":                                                         "",
	} {
		if got := otpCode(in); got != want {
			t.Errorf("otpCode(%q) = %q, want %q", in, got, want)
		}
	}
}
