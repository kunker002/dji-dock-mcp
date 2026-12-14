package dji

import "testing"

func TestParseTopic(t *testing.T) {
	k, sn, suf, ok := ParseTopic("thing/product/ABC123/services_reply")
	if !ok || k != "thing" || sn != "ABC123" || suf != "services_reply" {
		t.Fatalf("%v %v %v %v", k, sn, suf, ok)
	}
	_, _, suf, ok = ParseTopic("thing/product/ABC123/property/set_reply")
	if !ok || suf != "property/set_reply" {
		t.Fatalf("%v %v", suf, ok)
	}
	if _, _, _, ok := ParseTopic("foo/bar"); ok {
		t.Fatal("expected failure")
	}
}

func TestModelName(t *testing.T) {
	if ModelName(3, 2, 0) != "DJI Dock 2" || ModelName(9, 9, 9) != "9-9-9" {
		t.Fatal("model name")
	}
}
