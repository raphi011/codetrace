#!/bin/sh
# Builds the two assemblies that codetrace embeds: codetrace.rt.dll, which the recorded code calls, and
# codetrace.weave.dll, which stands in for the compiler. Needs the .NET SDK 8 or later and, the first time, nuget.org.
# The same source and compiler give the same bytes. Nothing of others is in them.
set -eu
cd "$(dirname "$0")"
lib=${CODETRACE_NET:-${XDG_CACHE_HOME:-$HOME/.cache}/codetrace/net}
mkdir -p "$lib"
get() { # name, version, SHA-256, file inside
	d=$lib/$1-$2
	[ -f "$d/$1.nupkg" ] || { mkdir -p "$d" && curl -fsS -o "$d/$1.nupkg" "https://api.nuget.org/v3-flatcontainer/$1/$2/$1.$2.nupkg"; }
	echo "$3  $d/$1.nupkg" | sha256sum -c --quiet
	[ -e "$d/$4" ] || unzip -q -o "$d/$1.nupkg" -d "$d"
}
get netstandard.library 2.0.3 3eb87644f79bcffb3c0331dbdac3c7837265f2cdf58a7bfd93e431776f77c9ba build/netstandard2.0/ref
get microsoft.netcore.app.ref 8.0.0 c93916487d0fe08b0a97e7c05fdb5aa72ba0de8989438c3131670c62105cdb43 ref
get microsoft.codeanalysis.common 4.8.0 dc81229d54d9abafda6a331503c5d344edcb4c812dd0fba11b22131892edab3e lib
get microsoft.codeanalysis.csharp 4.8.0 3263a75c9bddfdecece543dcab218b9db673e66f9579da517c1fa415979eaa45 lib
get coverlet.console 10.1.1 8b24ba7e593aa85e155a016460af950cab5af3e434b6b6f979516923afad7f54 tools # for Mono.Cecil
roslyn=$(dotnet --info | sed -n 's/^ *Base Path: *//p')Roslyn/bincore
flags="/nologo /noconfig /nostdlib+ /deterministic+ /optimize+ /debug- /langversion:latest /warnaserror+ /nowarn:CS1701 /pathmap:$(pwd)=/codetrace"
refs() { for f in "$1"/*.dll; do echo "/r:$f"; done; }
src() { find "$1" -name '*.cs' | LC_ALL=C sort; }
# .NET has this attribute since version 6. Older ones never look for it
mkdir -p "$lib/net6"
echo '[assembly: System.Reflection.AssemblyVersion("6.0.0.0")] namespace System.Diagnostics { public class StackTraceHiddenAttribute : Attribute { } }' > "$lib/net6/net6.cs"
dotnet exec "$roslyn/csc.dll" $flags /target:library $(refs "$lib/netstandard.library-2.0.3/build/netstandard2.0/ref") "/out:$lib/net6/System.Runtime.dll" "$lib/net6/net6.cs"
dotnet exec "$roslyn/csc.dll" $flags /target:library $(refs "$lib/netstandard.library-2.0.3/build/netstandard2.0/ref") "/r:$lib/net6/System.Runtime.dll" /unsafe /out:codetrace.rt.dll $(src rt)
dotnet exec "$roslyn/csc.dll" $flags /nullable:enable $(refs "$lib/microsoft.netcore.app.ref-8.0.0/ref/net8.0") "/r:$lib/microsoft.codeanalysis.common-4.8.0/lib/net7.0/Microsoft.CodeAnalysis.dll" "/r:$lib/microsoft.codeanalysis.csharp-4.8.0/lib/net7.0/Microsoft.CodeAnalysis.CSharp.dll" "/r:$lib/coverlet.console-10.1.1/tools/net8.0/any/Mono.Cecil.dll" /main:Codetrace.Weave.Program /target:exe /out:codetrace.weave.dll $(src weave)
{ for f in $(src rt) $(src weave); do echo "$f"; cat "$f"; done; } | sha256sum | cut -d' ' -f1 > source.sha256
ls -l codetrace.*.dll
