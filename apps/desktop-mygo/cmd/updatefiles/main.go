// Command updatefiles writes the signed update archive and manifest of one finished app bundle (internal/updatefiles), for
// the production release scripts. It uploads nothing.
//
//	MYGO_UPDATER_PRIVATE_KEY=... go run ./cmd/updatefiles -profile mygo.release.json -target darwin-arm64 \
//	    -bundle "<dir>/Dringg Phone.app" -out <dir> [-changelog CHANGELOG.md]
//	go run ./cmd/updatefiles -verify -profile mygo.release.json -target darwin-arm64 -out <dir>
//
// The signing key comes from the MYGO_UPDATER_PRIVATE_KEY environment variable (the contents of mygo-update.key) or from the
// file -key-file names; never from an argument. It is not printed. -verify needs no key: it checks the two files in -out
// against the profile's public key.
package main

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"dringgphone/desktop/internal/updatefiles"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "updatefiles:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("updatefiles", flag.ContinueOnError)
	profilePath := fs.String("profile", "", "the release configuration (mygo.release.json)")
	target := fs.String("target", "", "MyGo's platform name, such as darwin-arm64")
	bundle := fs.String("bundle", "", "the finished app bundle")
	out := fs.String("out", "", "the folder that receives (or, with -verify, holds) the archive and the manifest")
	keyFile := fs.String("key-file", "", "the file of the update signing key, instead of MYGO_UPDATER_PRIVATE_KEY")
	changelog := fs.String("changelog", "", "a Markdown changelog whose section of this version becomes the release notes")
	verify := fs.Bool("verify", false, "only check the files in -out against the profile's public key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *profilePath == "" || *target == "" || *out == "" || fs.NArg() != 0 {
		return errors.New("-profile, -target and -out are required")
	}
	profile, err := updatefiles.LoadProfile(*profilePath)
	if err != nil {
		return err
	}
	if *verify {
		if err := updatefiles.Verify(profile, *target, *out); err != nil {
			return err
		}
		fmt.Println("verified")
		return nil
	}
	if *bundle == "" {
		return errors.New("-bundle is required")
	}
	key, err := signingKey(*keyFile)
	if err != nil {
		return err
	}
	notes := ""
	if *changelog != "" {
		data, err := os.ReadFile(*changelog)
		if err != nil {
			return err
		}
		if notes = updatefiles.ReleaseNotes(string(data), profile.Version); notes == "" {
			return fmt.Errorf("%s has no notes for %s: add a \"## %s\" section", *changelog, profile.Version, profile.Version)
		}
	}
	res, err := updatefiles.Write(updatefiles.Options{Profile: profile, Target: *target, Bundle: *bundle, OutDir: *out, Key: key, Notes: notes})
	if err != nil {
		return err
	}
	// The receipt: paths, size, digest and URL. Never the key or the signature's input.
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"archive": res.Archive, "manifest": res.Manifest, "bytes": res.Size, "sha256": res.SHA256, "url": res.URL})
}

// signingKey reads the key from the environment or the file; the text is not kept and never appears in an error.
func signingKey(file string) (ed25519.PrivateKey, error) {
	text := os.Getenv("MYGO_UPDATER_PRIVATE_KEY")
	if text == "" && file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, errors.New("the update signing key file cannot be read")
		}
		text = string(data)
	}
	if text == "" {
		return nil, errors.New("no update signing key: set MYGO_UPDATER_PRIVATE_KEY or -key-file")
	}
	return updatefiles.ParsePrivateKey(text)
}
