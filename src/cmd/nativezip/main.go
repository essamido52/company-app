// nativezip writes the release bundle in the shape every published updater can read.
//
// PowerShell's Compress-Archive writes entry names with BACKSLASHES and adds a directory
// entry for every folder (PySide6\plugins\). Older builds in the field mishandle that dir
// entry: they create it as an empty file, the next file under it fails, and the update dies
// half-extracted with "The system cannot find the path specified". A zip with forward
// slashes and no directory entries needs no such handling and installs everywhere.
//
//	go run ./cmd/nativezip -dir build/dist/Zaynox -out build/dist/Zaynox-windows-amd64-native.zip \
//	    -sum build/dist/Zaynox-windows-amd64-native.zip.sha256
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func main() {
	dir := flag.String("dir", "", "bundle folder to zip (its own name becomes the top folder in the zip)")
	out := flag.String("out", "", "zip to write")
	sumOut := flag.String("sum", "", "optional path for the bare sha256 file the updater reads")
	flag.Parse()
	if *dir == "" || *out == "" {
		fmt.Println("usage: nativezip -dir FOLDER -out ZIP [-sum FILE]")
		os.Exit(2)
	}
	if err := run(*dir, *out, *sumOut); err != nil {
		fmt.Println("FAIL:", err)
		os.Exit(1)
	}
}

func run(dir, out, sumOut string) error {
	dir = filepath.Clean(dir)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	var files []string
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files) // deterministic: the same bundle always gives the same bytes
	if len(files) == 0 {
		return fmt.Errorf("%s has no files", dir)
	}
	top := filepath.Base(dir)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	h := sha256.New()
	zw := zip.NewWriter(io.MultiWriter(f, h))
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, p := range files {
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			f.Close()
			return err
		}
		name := top + "/" + filepath.ToSlash(rel)
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp})
		if err != nil {
			f.Close()
			return err
		}
		src, err := os.Open(p)
		if err != nil {
			f.Close()
			return err
		}
		if _, err := io.Copy(w, src); err != nil {
			src.Close()
			f.Close()
			return err
		}
		src.Close()
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if sumOut != "" {
		if err := os.WriteFile(sumOut, []byte(sum+"\n"), 0o644); err != nil {
			return err
		}
	}
	st, err := os.Stat(out)
	if err != nil {
		return err
	}
	fmt.Printf("nativezip: %s (%d files, %d bytes) sha256 %s\n", out, len(files), st.Size(), sum)
	return nil
}
