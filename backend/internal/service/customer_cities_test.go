package service

import (
	"context"
	"fmt"
	"testing"
)

// The city suggestions: one per city whatever its capitals or extra spaces, spelled the way it was typed
// most often, the most used first, and no empty city.
func TestCustomerCities(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	if got, err := s.CustomerCities(ctx); err != nil || len(got) != 0 {
		t.Fatalf("no customers: %v %v", got, err)
	}
	for i, city := range []string{"Surat", "surat", " Surat ", "Rajkot", "rajkot", "RAJKOT", "Rajkot", "Ahmedabad", "", "   ", "New  Delhi", "New Delhi"} {
		if _, err := s.AddCustomer(ctx, 0, CustomerInput{Name: fmt.Sprint("C", i), Mobile: fmt.Sprintf("98765%05d", i), City: city}, 0); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.CustomerCities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Rajkot", "Surat", "New Delhi", "Ahmedabad"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("cities = %q, want %q", got, want)
	}
}
