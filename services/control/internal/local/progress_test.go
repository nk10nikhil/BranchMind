package local

import (
	"fmt"
	"strings"
	"testing"
)

const first = `{"transitions":0,"pruned":0,"nodes":[{"from":-1,"action":"start","difference":false}]}` + "\n"
const result = `{"reportId":"example","units":1,"verdict":"passed"}` + "\n"

func TestWorkerStreamFraming(t *testing.T) {
	input := first + result
	for i := range len(input) {
		var stream workerStream
		for _, chunk := range []string{input[:i], input[i:]} {
			if _, err := stream.Write([]byte(chunk)); err != nil {
				t.Fatal(i, err)
			}
		}
		if w, err := stream.finish(1); err != nil || w.ReportID != "example" {
			t.Fatalf("split at %d: %v", i, err)
		}
	}
}

func TestWorkerStreamRejectsMalformedSnapshots(t *testing.T) {
	for name, input := range map[string]string{
		"missing counter":    strings.Replace(first, `"pruned":0,`, "", 1),
		"missing flag":       strings.Replace(first, `,"difference":false`, "", 1),
		"null flag":          strings.Replace(first, `false`, "null", 1),
		"duplicate property": strings.Replace(first, `"from"`, `"from":0,"from"`, 1),
		"content":            strings.Replace(first, `"from"`, `"text":"city","from"`, 1),
		"invalid parent":     strings.Replace(first, "-1", "0", 1),
		"changed prefix":     first + strings.Replace(strings.Replace(first, "false", "true", 1), "transitions\":0", "transitions\":2", 1),
		"oversize":           strings.Repeat(" ", 16385) + first,
		"overflow":           strings.Replace(first, `"pruned":0`, `"pruned":9223372036854775807`, 1),
		"backward":           first + first,
		"second receipt":     first + result,
		"missing snapshot":   "",
	} {
		t.Run(name, func(t *testing.T) {
			var stream workerStream
			if _, err := stream.Write([]byte(input + result)); err == nil {
				if _, err = stream.finish(1); err == nil {
					t.Fatal("invalid stream accepted")
				}
			}
		})
	}
}

func TestWorkerStreamBound(t *testing.T) {
	var stream workerStream
	for i := range 1205 {
		input := fmt.Sprintf(`{"transitions":%d,"pruned":0,"nodes":[]}`+"\n", i)
		if _, err := stream.Write([]byte(input)); (err == nil) != (i < 1204) {
			t.Fatal(i, err)
		}
	}
}
