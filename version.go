package main

import (
	"fmt"
	"io"
	"runtime/debug"
)

// version は cc-pages の版。
//
// Release の build は -ldflags "-X main.version=<tag>" で tag (v0.1.0 など) を埋める
// (.github/scripts/windows-dist.sh)。名前を変えると埋まらなくなり、Release の exe が
// tag の版を出さなくなる (release.yml の smoke が落ちる)。空のままの build は
// versionString が Go の残した版から決める。
var version string

// cmdVersion は "cc-pages <版>" を 1 行で out に出す。
//
// 入れた exe の版を確かめる側 (dotfiles の Windows の runner など) がこの 1 行を読むので、
// 形を変えない。版は tag のまま (v を付けたまま) 出し、Release の tag と突き合わせられるようにする。
func cmdVersion(args []string, out io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("余分な引数がある: %q", args)
	}
	_, err := fmt.Fprintf(out, "cc-pages %s\n", versionString())
	return err
}

// versionString は cc-pages の版を返す。
func versionString() string {
	return resolveVersion(version, debug.ReadBuildInfo)
}

// resolveVersion は版を決める。
//
// ldflags で埋めた版 (stamped) → Go が build に残した main module の版 → "dev" の順。
// Go の残す版は、go install で入れたならその版 (v0.1.0)、git の clone で go build したなら
// commit から作った版 (v0.0.0-<日時>-<commit の先頭> など。手元の変更があれば +dirty が付く)。
// git の外で build した・-buildvcs=false のときは "(devel)" になるので、dev にする。
func resolveVersion(stamped string, buildInfo func() (*debug.BuildInfo, bool)) string {
	if stamped != "" {
		return stamped
	}
	if bi, ok := buildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}
