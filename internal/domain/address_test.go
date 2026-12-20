package domain

import "testing"

func TestAddressNormalize(t *testing.T) {
	cases := []struct {
		name string
		in   Address
		want Address
		ok   bool
	}{
		{"empty clears", Address{}, Address{}, true},
		{"full address, spaces tidied", Address{Line1: "  Flat 12,  Sea View ", Line2: "Juhu Road", Landmark: "Near the park", Pincode: " 400049 ", State: "Maharashtra"},
			Address{Line1: "Flat 12, Sea View", Line2: "Juhu Road", Landmark: "Near the park", Pincode: "400049", State: "Maharashtra"}, true},
		{"pincode only", Address{Pincode: "110001"}, Address{Pincode: "110001"}, true},
		{"pincode starting with 0", Address{Pincode: "012345"}, Address{}, false},
		{"pincode too short", Address{Pincode: "40004"}, Address{}, false},
		{"special character in line 1", Address{Line1: "Flat #12"}, Address{}, false},
		{"special character in landmark", Address{Landmark: "Opp. mall @ corner"}, Address{}, false},
		{"line too long", Address{Line2: string(make([]byte, 121))}, Address{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.in.Normalize()
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok=%v", err, tc.ok)
			}
			if tc.ok && got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestUpdateProfileKeepsAddress(t *testing.T) {
	u := &User{Name: "Api Tester", Avatar: "face-1"}
	in := ProfileUpdate{Name: "Api Tester", City: "Mumbai", Address: Address{Line1: "Flat 12", Line2: "Juhu Road", Pincode: "400049", State: "Maharashtra"}}
	if err := u.UpdateProfile(in); err != nil {
		t.Fatal(err)
	}
	if u.Address != in.Address || u.City != "Mumbai" {
		t.Fatalf("address not kept: %+v city %q", u.Address, u.City)
	}
	bad := in
	bad.Address.Pincode = "12"
	if err := u.UpdateProfile(bad); err == nil {
		t.Fatal("a bad pincode was accepted")
	}
	if u.Address.Pincode != "400049" {
		t.Fatalf("a rejected update changed the address: %+v", u.Address)
	}
}
