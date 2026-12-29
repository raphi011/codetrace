#!/bin/sh
# Builds agent.jar from src, with ASM in a package of its own. Needs a JDK and, the first time, Maven Central.
set -eu
cd "$(dirname "$0")"
v=9.11.1
lib=${CODETRACE_ASM:-${XDG_CACHE_HOME:-$HOME/.cache}/codetrace/asm}
mkdir -p "$lib"
get() {
	[ -f "$lib/$1-$v.jar" ] || curl -fsS -o "$lib/$1-$v.jar" "https://repo1.maven.org/maven2/org/ow2/asm/$1/$v/$1-$v.jar"
	echo "$2  $lib/$1-$v.jar" | sha256sum -c --quiet
}
get asm ae4e6e10d59d0a1500317764b21881ad883f8550e33c66e6142f7032c6fb566c
get asm-tree 2b15c3c1b288a9fad3bb2cd6d988ba9521554914ed1f2a2029141fa3f483154a
get asm-commons 6a5095ec53726156a78b2cd2efd45bc4e877754eca7c234f61224a53d6bfa661
java -cp "$lib/asm-$v.jar:$lib/asm-tree-$v.jar:$lib/asm-commons-$v.jar" Build.java src agent.jar "$lib/asm-$v.jar" "$lib/asm-tree-$v.jar"
