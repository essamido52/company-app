package app

import "testing"

func TestStreamD_DepSuggest(t *testing.T) {
	g := sdTestGW(t)
	d := sdNewProject(t, g, "dp")
	sdWriteFile(t, d, "go.mod", "module me/app\n\ngo 1.22\n\nrequire github.com/have/it v1.0.0\n")
	sdWriteFile(t, d, "main.go", "package main\n\nimport (\n\t\"fmt\"\n\t\"me/app/sub\"\n\t\"github.com/have/it\"\n\t\"github.com/new/pkg/v2\"\n)\n")
	sdWriteFile(t, d, "a.py", "import os\nimport requests\nfrom PIL import Image\nimport helper\nimport yaml\n")
	sdWriteFile(t, d, "helper.py", "x=1\n")
	sdWriteFile(t, d, "requirements.txt", "pyyaml==6\n")
	sdWriteFile(t, d, "web.js", "import React from 'react'\nconst fs = require('fs')\nimport x from './local'\nimport s from '@scope/pkg/deep'\nimport h from 'have'\n")
	sdWriteFile(t, d, "package.json", `{"dependencies":{"have":"1"}}`)
	sdWriteFile(t, d, "node_modules/junk/i.js", "import z from 'zzz'\n")
	deps := sdDetectDeps(d)
	got := map[string]string{}
	for _, x := range deps {
		got[x.Lang+":"+x.Name] = x.Suggest
	}
	want := map[string]string{
		"go:github.com/new/pkg/v2": "go get github.com/new/pkg/v2",
		"python:requests":          "pip install requests",
		"python:PIL":               "pip install pillow",
		"js:react":                 "npm install react",
		"js:@scope/pkg":            "npm install @scope/pkg",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: %q (all: %v)", k, got[k], got)
		}
	}
	m := sdMux(g)
	c, o := sdDo(t, m, "GET", "/api/d/deps?project=dp", nil)
	if c != 200 || o["count"] != float64(5) {
		t.Fatalf("%d %v", c, o)
	}
	if c, _ := sdDo(t, m, "GET", "/api/d/deps?project=..%2Fx", nil); c != 400 {
		t.Fatal("traversal name")
	}
	if c, _ := sdDo(t, m, "GET", "/api/d/deps?project=nope", nil); c != 404 {
		t.Fatal("missing project")
	}
}
