//go:build cgo

package extractor_test

// conformance_fixtures_test.go — the contract fixtures, one small project per language and case.

import (
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

func ccLanguages() []ccLanguage {
	return []ccLanguage{
		{name: "kotlin", newEx: func() domainmap.Extractor { return extractor.NewKotlinTSExtractor() }, cases: ccKotlin()},
		{name: "python", newEx: func() domainmap.Extractor { return extractor.NewPyTSExtractor() }, cases: ccPython()},
		{name: "typescript", newEx: func() domainmap.Extractor { return extractor.NewTSTSExtractor() }, cases: ccTypeScript()},
		{name: "csharp", newEx: func() domainmap.Extractor { return extractor.NewCSTSExtractor() }, cases: ccCSharp()},
		{name: "swift", newEx: func() domainmap.Extractor { return extractor.NewSwiftTSExtractor() }, cases: ccSwift()},
		{name: "c", newEx: func() domainmap.Extractor { return extractor.NewCTSExtractor() }, cases: ccC()},
		{name: "cpp", newEx: func() domainmap.Extractor { return extractor.NewCppTSExtractor() }, cases: ccCpp()},
		{name: "rust", newEx: func() domainmap.Extractor { return extractor.NewRustExtractor() }, cases: ccRust()},
		{name: "dart", newEx: func() domainmap.Extractor { return extractor.NewDartExtractor() }, cases: ccDart()},
		{name: "go/syntax", newEx: func() domainmap.Extractor { return extractor.NewGoExtractor() }, mode: domainmap.ExtractModeSyntax, cases: ccGo()},
		{name: "go/type_check", newEx: func() domainmap.Extractor { return extractor.NewGoExtractor() }, mode: domainmap.ExtractModeTypeCheck, cases: ccGo()},
	}
}

// ccGo is two files of one package in a module: Go names by package, so the same package needs no import.
func ccGo() map[ccCase]ccFixture {
	mod := "module example.com/fx\n\ngo 1.22\n"
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"go.mod":  mod,
				"gate.go": "package fx\n\ntype Gate struct{}\n\nfunc (Gate) Due() bool { return true }\n",
				"host.go": "package fx\n\nfunc CallRecv(g Gate) bool {\n\treturn g.Due()\n}\n",
			},
			callerFile: "host.go", caller: "CallRecv", calleeFile: "gate.go", callee: "Due",
		},
		ccFree: {
			files: map[string]string{
				"go.mod":  mod,
				"util.go": "package fx\n\nfunc FmtValue(x int) int { return x }\n",
				"use.go":  "package fx\n\nfunc CallFree() int {\n\treturn FmtValue(1)\n}\n",
			},
			callerFile: "use.go", caller: "CallFree", calleeFile: "util.go", callee: "FmtValue",
		},
	}
}

func ccKotlin() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"Gate.kt": "package p\n\nclass Gate {\n    fun due(): Boolean = true\n}\n",
				"Host.kt": "package p\n\nclass Host(private val gate: Gate) {\n    fun callRecv() {\n        gate.due()\n    }\n}\n",
			},
			callerFile: "Host.kt", caller: "callRecv", calleeFile: "Gate.kt", callee: "due",
		},
		ccFree: {
			files: map[string]string{
				"Util.kt": "package p\n\nfun fmtValue(x: Int): Int = x\n",
				"Use.kt":  "package p\n\nfun callFree() {\n    fmtValue(1)\n}\n",
			},
			callerFile: "Use.kt", caller: "callFree", calleeFile: "Util.kt", callee: "fmtValue",
		},
		ccUnresolved: {
			files:      map[string]string{"Caller.kt": "package p\n\nclass Caller {\n    fun callUnres() {\n        mystery.go()\n    }\n}\n"},
			callerFile: "Caller.kt", caller: "callUnres", written: "mystery.go",
		},
	}
}

func ccPython() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"gate.py": "class Gate:\n    def due(self):\n        return True\n",
				"host.py": "from gate import Gate\n\n\nclass Host:\n    def call_recv(self, gate: Gate):\n        gate.due()\n",
			},
			callerFile: "host.py", caller: "call_recv", calleeFile: "gate.py", callee: "due",
		},
		ccFree: {
			files: map[string]string{
				"util.py": "def fmt_value(x):\n    return x\n",
				"use.py":  "from util import fmt_value\n\n\ndef call_free():\n    fmt_value(1)\n",
			},
			callerFile: "use.py", caller: "call_free", calleeFile: "util.py", callee: "fmt_value",
		},
		ccUnresolved: {
			files:      map[string]string{"caller.py": "class Caller:\n    def call_unres(self):\n        mystery.go()\n"},
			callerFile: "caller.py", caller: "call_unres", written: "mystery.go",
		},
	}
}

func ccTypeScript() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"gate.ts": "export class Gate {\n  due(): boolean {\n    return true;\n  }\n}\n",
				"host.ts": "import { Gate } from './gate';\n\nexport class Host {\n  callRecv(gate: Gate): void {\n    gate.due();\n  }\n}\n",
			},
			callerFile: "host.ts", caller: "callRecv", calleeFile: "gate.ts", callee: "due",
		},
		ccFree: {
			files: map[string]string{
				"util.ts": "export function fmtValue(x: number): number {\n  return x;\n}\n",
				"use.ts":  "import { fmtValue } from './util';\n\nexport function callFree(): void {\n  fmtValue(1);\n}\n",
			},
			callerFile: "use.ts", caller: "callFree", calleeFile: "util.ts", callee: "fmtValue",
		},
		ccUnresolved: {
			files:      map[string]string{"caller.ts": "export function callUnres(): void {\n  mystery.go();\n}\n"},
			callerFile: "caller.ts", caller: "callUnres", written: "mystery.go",
		},
	}
}

func ccCSharp() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"Gate.cs": "namespace P\n{\n    public class Gate\n    {\n        public bool Due() { return true; }\n    }\n}\n",
				"Host.cs": "namespace P\n{\n    public class Host\n    {\n        public void CallRecv(Gate gate)\n        {\n            gate.Due();\n        }\n    }\n}\n",
			},
			callerFile: "Host.cs", caller: "CallRecv", calleeFile: "Gate.cs", callee: "Due",
		},
		ccFree: {
			files: map[string]string{
				"Util.cs": "namespace P\n{\n    public static class Util\n    {\n        public static int FmtValue(int x) { return x; }\n    }\n}\n",
				"Use.cs":  "namespace P\n{\n    public class Use\n    {\n        public void CallFree()\n        {\n            Util.FmtValue(1);\n        }\n    }\n}\n",
			},
			callerFile: "Use.cs", caller: "CallFree", calleeFile: "Util.cs", callee: "FmtValue",
		},
		ccUnresolved: {
			files:      map[string]string{"Caller.cs": "namespace P\n{\n    public class Caller\n    {\n        public void CallUnres()\n        {\n            mystery.Go();\n        }\n    }\n}\n"},
			callerFile: "Caller.cs", caller: "CallUnres", written: "mystery.Go",
		},
	}
}

func ccSwift() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"Gate.swift": "class Gate {\n    func due() -> Bool { return true }\n}\n",
				"Host.swift": "class Host {\n    func callRecv(gate: Gate) {\n        gate.due()\n    }\n}\n",
			},
			callerFile: "Host.swift", caller: "callRecv", calleeFile: "Gate.swift", callee: "due",
		},
		ccFree: {
			files: map[string]string{
				"Util.swift": "func fmtValue(_ x: Int) -> Int { return x }\n",
				"Use.swift":  "func callFree() {\n    fmtValue(1)\n}\n",
			},
			callerFile: "Use.swift", caller: "callFree", calleeFile: "Util.swift", callee: "fmtValue",
		},
		ccUnresolved: {
			files:      map[string]string{"Caller.swift": "class Caller {\n    func callUnres() {\n        mystery.go()\n    }\n}\n"},
			callerFile: "Caller.swift", caller: "callUnres", written: "mystery.go",
		},
	}
}

func ccC() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccFree: {
			files: map[string]string{
				"util.h": "int fmt_value(int x);\n",
				"util.c": "#include \"util.h\"\n\nint fmt_value(int x) {\n    return x;\n}\n",
				"use.c":  "#include \"util.h\"\n\nint call_free(void) {\n    return fmt_value(1);\n}\n",
			},
			callerFile: "use.c", caller: "call_free", calleeFile: "util.c", callee: "fmt_value",
		},
		ccUnresolved: {
			files:      map[string]string{"caller.c": "int call_unres(void) {\n    return mystery_fn(1);\n}\n"},
			callerFile: "caller.c", caller: "call_unres", written: "mystery_fn",
		},
	}
}

func ccCpp() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"gate.hpp": "class Gate {\npublic:\n    bool due() { return true; }\n};\n",
				"host.cpp": "#include \"gate.hpp\"\n\nvoid call_recv(Gate& gate) {\n    gate.due();\n}\n",
			},
			callerFile: "host.cpp", caller: "call_recv", calleeFile: "gate.hpp", callee: "due",
		},
		ccFree: {
			files: map[string]string{
				"util.hpp": "inline int fmt_value(int x) {\n    return x;\n}\n",
				"use.cpp":  "#include \"util.hpp\"\n\nint call_free() {\n    return fmt_value(1);\n}\n",
			},
			callerFile: "use.cpp", caller: "call_free", calleeFile: "util.hpp", callee: "fmt_value",
		},
		ccUnresolved: {
			files:      map[string]string{"caller.cpp": "void call_unres() {\n    mystery.go();\n}\n"},
			callerFile: "caller.cpp", caller: "call_unres", written: "mystery.go",
		},
	}
}

func ccRust() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"gate.rs": "pub struct Gate;\n\nimpl Gate {\n    pub fn due(&self) -> bool {\n        true\n    }\n}\n",
				"host.rs": "use crate::gate::Gate;\n\npub fn call_recv(gate: &Gate) {\n    gate.due();\n}\n",
			},
			callerFile: "host.rs", caller: "call_recv", calleeFile: "gate.rs", callee: "due",
		},
		ccFree: {
			files: map[string]string{
				"util.rs": "pub fn fmt_value(x: i32) -> i32 {\n    x\n}\n",
				"use.rs":  "use crate::util::fmt_value;\n\npub fn call_free() {\n    fmt_value(1);\n}\n",
			},
			callerFile: "use.rs", caller: "call_free", calleeFile: "util.rs", callee: "fmt_value",
		},
		ccUnresolved: {
			files:      map[string]string{"caller.rs": "pub fn call_unres() {\n    mystery.go();\n}\n"},
			callerFile: "caller.rs", caller: "call_unres", written: "mystery.go",
		},
	}
}

func ccDart() map[ccCase]ccFixture {
	return map[ccCase]ccFixture{
		ccReceiver: {
			files: map[string]string{
				"gate.dart": "class Gate {\n  bool due() => true;\n}\n",
				"host.dart": "import 'gate.dart';\n\nclass Host {\n  void callRecv(Gate gate) {\n    gate.due();\n  }\n}\n",
			},
			callerFile: "host.dart", caller: "callRecv", calleeFile: "gate.dart", callee: "due",
		},
		ccFree: {
			files: map[string]string{
				"util.dart": "int fmtValue(int x) => x;\n",
				"use.dart":  "import 'util.dart';\n\nvoid callFree() {\n  fmtValue(1);\n}\n",
			},
			callerFile: "use.dart", caller: "callFree", calleeFile: "util.dart", callee: "fmtValue",
		},
		ccUnresolved: {
			files:      map[string]string{"caller.dart": "class Caller {\n  void callUnres() {\n    mystery.go();\n  }\n}\n"},
			callerFile: "caller.dart", caller: "callUnres", written: "mystery.go",
		},
	}
}
