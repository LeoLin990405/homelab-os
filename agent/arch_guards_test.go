package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type parsedProdFile struct {
	relPath string
	pkgDir  string
	isTest  bool
	raw     []byte
	fset    *token.FileSet
	file    *ast.File
}

func loadGoFiles(t *testing.T, includeTests bool) []parsedProdFile {
	t.Helper()
	var files []parsedProdFile
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		isTest := strings.HasSuffix(name, "_test.go")
		if isTest && !includeTests {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, path, raw, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		rel := filepath.ToSlash(filepath.Clean(path))
		files = append(files, parsedProdFile{
			relPath: rel,
			pkgDir:  filepath.ToSlash(filepath.Dir(rel)),
			isTest:  isTest,
			raw:     raw,
			fset:    fset,
			file:    af,
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk go files: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("expected at least one .go file under agent/")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].relPath < files[j].relPath })
	return files
}

func loadProdGoFiles(t *testing.T) []parsedProdFile {
	t.Helper()
	return loadGoFiles(t, false)
}

func countRawLines(raw []byte) int {
	if len(raw) == 0 {
		return 0
	}
	n := bytes.Count(raw, []byte{'\n'})
	if raw[len(raw)-1] != '\n' {
		n++
	}
	return n
}

var (
	archMACLiteralRE  = regexp.MustCompile(`\b(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}\b`)
	archRFC1918IPv4RE = regexp.MustCompile(`\b(?:192\.168\.\d{1,3}\.\d{1,3}|10\.\d{1,3}\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b`)
)

func isAllowedSyntheticMAC(mac string) bool {
	lower := strings.ToLower(mac)
	// All-zero, broadcast, and explicit synthetic bitmask patterns.
	switch lower {
	case "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff",
		"00:ff:ff:ff:ff:00", "00:00:aa:bb:cc:00", "00:00:dd:ee:ff:00":
		return true
	}
	// RFC 7042 IANA documentation unicast MACs and standard multicast test prefixes.
	if strings.HasPrefix(lower, "00:00:5e:00:53:") ||
		strings.HasPrefix(lower, "01:00:5e:") ||
		strings.HasPrefix(lower, "33:33:") {
		return true
	}
	// Locally-administered MACs have bit 1 (0x02) of octet 0 set (second hex char in [26aAeE]).
	octet0, err := strconv.ParseUint(lower[:2], 16, 8)
	if err != nil {
		return false
	}
	return (octet0 & 0x02) != 0
}

func isAllowedProdCIDRBoundary(relPath, line, match string) bool {
	allowedCIDRFile := relPath == "routes_policy6_apply.go" ||
		relPath == "ctl_nft.go" ||
		relPath == "device_kernel.go" ||
		relPath == "notify.go" ||
		relPath == "auth_session.go" ||
		relPath == "security_radar.go" ||
		relPath == "collect_clients.go" ||
		strings.HasPrefix(relPath, "internal/config/") ||
		strings.HasPrefix(relPath, "internal/httpx/") ||
		strings.HasPrefix(relPath, "internal/safeops/")
	if !allowedCIDRFile {
		return false
	}
	switch match {
	case "10." + "0.0.0":
		return strings.Contains(line, "10."+"0.0.0/8")
	case "172." + "16.0.0":
		return strings.Contains(line, "172."+"16.0.0/12")
	case "192." + "168.0.0":
		return strings.Contains(line, "192."+"168.0.0/16")
	default:
		return false
	}
}

func isAllowedRFC1918TestFile(relPath string) bool {
	switch relPath {
	case "internal/config/site_test.go",
		"gateway_inventory_test.go",
		"tools_test.go",
		"traffic_countries_test.go":
		return true
	default:
		return false
	}
}

func TestArch01_NoHardcodedHomeSecretsInProd(t *testing.T) {
	// Pattern-based checks across BOTH production and test Go files.
	// Guard itself contains zero real MACs or personal domains.
	forbiddenHomeSubnet := "192" + ".168.31."
	forbiddenLiterals := []string{
		"BE" + "6500",
		"RD" + "15",
		"主" + "卧",
		"次" + "卧",
		"客" + "厅",
		"书" + "房",
		"厨" + "房",
		"玄" + "关",
		"阳" + "台",
		"共" + "卫",
		"公" + "卫",
		"上海电信" + "测速节点",
	}
	lowerForbidden := make([]string, len(forbiddenLiterals))
	for i, s := range forbiddenLiterals {
		lowerForbidden[i] = strings.ToLower(s)
	}

	forbiddenProdLiterals := []string{
		"/mnt/" + "nvme-docker",
		"/mnt/" + "sata2-2",
		"/dev/" + "nvme0n1p4",
		"/dev/" + "sda2",
		"华东" + "电信",
	}

	var violations []string
	for _, pf := range loadGoFiles(t, true) {
		if !pf.isTest {
			ast.Inspect(pf.file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, ok := stringLiteralValue(lit)
				if !ok {
					return true
				}
				lowerVal := strings.ToLower(val)
				for _, needle := range forbiddenProdLiterals {
					if strings.Contains(lowerVal, strings.ToLower(needle)) {
						pos := pf.fset.Position(lit.Pos())
						violations = append(violations, fmt.Sprintf("%s:%d contains forbidden deployment storage/ISP literal %q", pf.relPath, pos.Line, needle))
					}
				}
				return true
			})
		}
		lines := strings.Split(string(pf.raw), "\n")
		for idx, line := range lines {
			lineNo := idx + 1
			// Pattern 1: Reject any non-locally-administered MAC literal across prod and test files.
			for _, mac := range archMACLiteralRE.FindAllString(line, -1) {
				if !isAllowedSyntheticMAC(mac) {
					violations = append(violations, fmt.Sprintf("%s:%d non-locally-administered MAC literal %q (use 02:00:...)", pf.relPath, lineNo, mac))
				}
			}

			// Pattern 2: Reject private IPv4 literals (strict in prod; never allow home /24 in tests).
			if strings.Contains(line, forbiddenHomeSubnet) {
				violations = append(violations, fmt.Sprintf("%s:%d contains forbidden home LAN subnet literal", pf.relPath, lineNo))
			}
			for _, ip := range archRFC1918IPv4RE.FindAllString(line, -1) {
				if pf.isTest {
					if !isAllowedRFC1918TestFile(pf.relPath) {
						violations = append(violations, fmt.Sprintf("%s:%d RFC1918 IPv4 literal %q in test (use RFC 5737 192.0.2.x / 198.51.100.x / 203.0.113.x)", pf.relPath, lineNo, ip))
					}
				} else if !isAllowedProdCIDRBoundary(pf.relPath, line, ip) {
					violations = append(violations, fmt.Sprintf("%s:%d hardcoded private IPv4 literal %q in production code", pf.relPath, lineNo, ip))
				}
			}

			// Pattern 3: Forbid deployment-specific AP model and room literals across prod and tests.
			if pf.relPath == "arch_guards_test.go" {
				continue
			}
			lowerLine := strings.ToLower(line)
			for i, needle := range lowerForbidden {
				if strings.Contains(lowerLine, needle) {
					violations = append(violations, fmt.Sprintf("%s:%d contains forbidden home/hardware literal %q", pf.relPath, lineNo, forbiddenLiterals[i]))
				}
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("hardcoded home/deployment secrets or non-synthetic fixtures found (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func isRecoverCallName(name string) bool {
	return name == "recover" || name == "recoverTask" || name == "RecoverTask"
}

func callExprTargetName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	default:
		return ""
	}
}

func stmtBlockHasDirectRecoverCall(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	found := false
	walk := func(n ast.Node) bool {
		if n == nil || found {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if isRecoverCallName(callExprTargetName(call)) {
				found = true
				return false
			}
		}
		return true
	}
	for _, stmt := range body.List {
		ast.Inspect(stmt, walk)
		if found {
			return true
		}
	}
	return false
}

func blockHasRecoverDefer(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	found := false
	walk := func(n ast.Node) bool {
		if n == nil || found {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		def, ok := n.(*ast.DeferStmt)
		if !ok || def.Call == nil {
			return true
		}
		if isRecoverCallName(callExprTargetName(def.Call)) {
			found = true
			return false
		}
		if lit, ok := def.Call.Fun.(*ast.FuncLit); ok {
			if stmtBlockHasDirectRecoverCall(lit.Body) {
				found = true
				return false
			}
		}
		return false
	}
	for _, stmt := range body.List {
		ast.Inspect(stmt, walk)
		if found {
			return true
		}
	}
	return false
}

func TestArch02_EveryProdGoroutineRecovers(t *testing.T) {
	files := loadProdGoFiles(t)

	// Index top-level functions and methods so named goroutine helpers (e.g. go a.runWorker(...))
	// can be verified to recover inside their own body.
	funcsByPkg := make(map[string]map[string][]*ast.FuncDecl)
	funcsByName := make(map[string][]*ast.FuncDecl)
	for _, pf := range files {
		if funcsByPkg[pf.pkgDir] == nil {
			funcsByPkg[pf.pkgDir] = make(map[string][]*ast.FuncDecl)
		}
		for _, decl := range pf.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil {
				continue
			}
			funcsByPkg[pf.pkgDir][fn.Name.Name] = append(funcsByPkg[pf.pkgDir][fn.Name.Name], fn)
			funcsByName[fn.Name.Name] = append(funcsByName[fn.Name.Name], fn)
		}
	}

	var violations []string
	for _, pf := range files {
		ast.Inspect(pf.file, func(n ast.Node) bool {
			goStmt, ok := n.(*ast.GoStmt)
			if !ok || goStmt.Call == nil {
				return true
			}
			pos := pf.fset.Position(goStmt.Pos())
			if lit, ok := goStmt.Call.Fun.(*ast.FuncLit); ok {
				if !blockHasRecoverDefer(lit.Body) {
					violations = append(violations, fmt.Sprintf("%s:%d inline goroutine missing defer recoverTask/recover()", pf.relPath, pos.Line))
				}
				return true
			}

			targetName := callExprTargetName(goStmt.Call)
			candidates := funcsByPkg[pf.pkgDir][targetName]
			if len(candidates) == 0 {
				candidates = funcsByName[targetName]
			}
			recovers := false
			for _, fn := range candidates {
				if blockHasRecoverDefer(fn.Body) {
					recovers = true
					break
				}
			}
			if !recovers {
				violations = append(violations, fmt.Sprintf("%s:%d goroutine helper %q does not defer recoverTask/recover()", pf.relPath, pos.Line, targetName))
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("unrecovered production goroutines found (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func formatFuncDeclName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	var recv string
	switch rt := fn.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := rt.X.(*ast.Ident); ok {
			recv = "*" + id.Name
		}
	case *ast.Ident:
		recv = rt.Name
	}
	if recv == "" {
		return fn.Name.Name
	}
	return "(" + recv + ")." + fn.Name.Name
}

func TestArch03_FileAndFunctionSizeBudgets(t *testing.T) {
	const (
		maxFileLines = 800
		maxFuncLines = 155
	)

	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		fileLines := countRawLines(pf.raw)
		if fileLines > maxFileLines {
			violations = append(violations, fmt.Sprintf("%s: %d lines exceeds file budget <= %d", pf.relPath, fileLines, maxFileLines))
		}
		for _, decl := range pf.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			start := pf.fset.Position(fn.Pos()).Line
			end := pf.fset.Position(fn.End()).Line
			span := end - start + 1
			if span > maxFuncLines {
				violations = append(violations, fmt.Sprintf("%s:%d func %s is %d lines (budget <= %d)", pf.relPath, start, formatFuncDeclName(fn), span, maxFuncLines))
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("file or function size budget exceeded (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func stmtCallsWriteHeader(stmt ast.Stmt) bool {
	es, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "WriteHeader"
}

func stmtCallsWriteJSON(stmt ast.Stmt) bool {
	es, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	name := callExprTargetName(call)
	return name == "writeJSON" || name == "WriteJSON"
}

func TestArch04_NoWriteHeaderBeforeWriteJSON(t *testing.T) {
	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		ast.Inspect(pf.file, func(n ast.Node) bool {
			blk, ok := n.(*ast.BlockStmt)
			if !ok {
				return true
			}
			for i := 0; i < len(blk.List)-1; i++ {
				if stmtCallsWriteHeader(blk.List[i]) && stmtCallsWriteJSON(blk.List[i+1]) {
					pos := pf.fset.Position(blk.List[i].Pos())
					violations = append(violations, fmt.Sprintf("%s:%d WriteHeader immediately followed by writeJSON (use writeJSONStatus)", pf.relPath, pos.Line))
				}
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("WriteHeader followed by writeJSON found (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func isAtomicWriteCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	name := callExprTargetName(call)
	return name == "atomicWriteFile" || name == "AtomicWriteFile"
}

func TestArch05_NoSilentAtomicWriteDiscard(t *testing.T) {
	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		ast.Inspect(pf.file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range node.Rhs {
					if !isAtomicWriteCall(rhs) {
						continue
					}
					if i < len(node.Lhs) {
						if id, ok := node.Lhs[i].(*ast.Ident); ok && id.Name == "_" {
							pos := pf.fset.Position(node.Pos())
							violations = append(violations, fmt.Sprintf("%s:%d silent discard `_ = atomicWriteFile(...)`", pf.relPath, pos.Line))
						}
					}
				}
			case *ast.ExprStmt:
				if isAtomicWriteCall(node.X) {
					pos := pf.fset.Position(node.Pos())
					violations = append(violations, fmt.Sprintf("%s:%d unchecked call `atomicWriteFile(...)`", pf.relPath, pos.Line))
				}
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("silent atomicWriteFile error discards found (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func isRawRequestBodyExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		if e.Sel.Name != "Body" {
			return false
		}
		id, ok := e.X.(*ast.Ident)
		return ok && (id.Name == "r" || id.Name == "req")
	case *ast.CallExpr:
		// Catch wrappers like io.LimitReader(r.Body, ...) and http.MaxBytesReader(w, r.Body, ...).
		for _, arg := range e.Args {
			if isRawRequestBodyExpr(arg) {
				return true
			}
		}
	case *ast.ParenExpr:
		return isRawRequestBodyExpr(e.X)
	}
	return false
}

func TestArch06_NoRawRequestBodyJSONDecode(t *testing.T) {
	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		if pf.relPath == "http_middleware.go" || strings.HasPrefix(pf.relPath, "internal/httpx/") {
			continue
		}
		ast.Inspect(pf.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "NewDecoder" {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "json" {
				return true
			}
			if isRawRequestBodyExpr(call.Args[0]) {
				pos := pf.fset.Position(call.Pos())
				violations = append(violations, fmt.Sprintf("%s:%d direct json.NewDecoder on request body (use decodeJSONBody)", pf.relPath, pos.Line))
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("direct json.NewDecoder calls on HTTP request bodies found (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func isShellBinary(name string) bool {
	switch name {
	case "sh", "/bin/sh", "bash", "/bin/bash":
		return true
	default:
		return false
	}
}

func isShellDashCFlag(flag string) bool {
	return flag == "-c" || flag == "-lc" || flag == "-ec"
}

func TestArch07_NoShellCommandConcat(t *testing.T) {
	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		ast.Inspect(pf.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}

			var nameIdx, flagIdx, scriptIdx int
			allowStaticScript := false
			switch {
			case pkg.Name == "exec" && sel.Sel.Name == "Command":
				nameIdx, flagIdx, scriptIdx = 0, 1, 2
			case pkg.Name == "exec" && sel.Sel.Name == "CommandContext":
				nameIdx, flagIdx, scriptIdx = 1, 2, 3
			case pkg.Name == "sysx" && sel.Sel.Name == "Command":
				nameIdx, flagIdx, scriptIdx = 1, 2, 3
				allowStaticScript = true
			default:
				return true
			}
			if len(call.Args) <= flagIdx {
				return true
			}
			bin, okBin := stringLiteralValue(call.Args[nameIdx])
			flag, okFlag := stringLiteralValue(call.Args[flagIdx])
			if !okBin || !okFlag || !isShellBinary(bin) || !isShellDashCFlag(flag) {
				return true
			}
			if allowStaticScript && len(call.Args) > scriptIdx {
				if _, isConst := stringLiteralValue(call.Args[scriptIdx]); isConst {
					return true
				}
			}
			pos := pf.fset.Position(call.Pos())
			violations = append(violations, fmt.Sprintf("%s:%d forbidden shell invocation %s.%s(%q, %q, ...)", pf.relPath, pos.Line, pkg.Name, sel.Sel.Name, bin, flag))
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("forbidden shell command invocations found (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func TestArch08_AgentStructModularized(t *testing.T) {
	const (
		maxAgentFields  = 15
		maxAgentMethods = 60
		maxRootLinePct  = 30.0
	)

	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, "agent.go", nil, 0)
	if err != nil {
		t.Fatalf("parse agent.go: %v", err)
	}

	var agentStruct *ast.StructType
	for _, decl := range af.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Agent" {
				continue
			}
			if st, ok := ts.Type.(*ast.StructType); ok {
				agentStruct = st
			}
		}
	}
	if agentStruct == nil || agentStruct.Fields == nil {
		t.Fatal("type Agent struct not found in agent.go")
	}
	fieldCount := 0
	embeddedCount := 0
	for _, f := range agentStruct.Fields.List {
		if len(f.Names) == 0 {
			embeddedCount++
			fieldCount++
		} else {
			fieldCount += len(f.Names)
		}
	}
	if embeddedCount > 0 {
		t.Fatalf("Agent struct has %d anonymous/embedded fields (want 0); use explicit named domain fields", embeddedCount)
	}
	if fieldCount > maxAgentFields {
		t.Fatalf("Agent struct has %d fields (budget <= %d); decompose into domain sub-structs/services", fieldCount, maxAgentFields)
	}

	files := loadProdGoFiles(t)
	agentMethodCount := 0
	rootLines := 0
	totalLines := 0
	for _, pf := range files {
		lines := countRawLines(pf.raw)
		totalLines += lines
		if pf.pkgDir == "." {
			rootLines += lines
			for _, decl := range pf.file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
					continue
				}
				var recvName string
				switch rt := fn.Recv.List[0].Type.(type) {
				case *ast.StarExpr:
					if id, ok := rt.X.(*ast.Ident); ok {
						recvName = id.Name
					}
				case *ast.Ident:
					recvName = rt.Name
				}
				if recvName == "Agent" {
					agentMethodCount++
				}
			}
		}
	}
	if agentMethodCount > maxAgentMethods {
		t.Fatalf("Agent has %d methods in root package (budget <= %d); move route handlers and domain bridges to dedicated types", agentMethodCount, maxAgentMethods)
	}
	if totalLines > 0 {
		rootPct := 100.0 * float64(rootLines) / float64(totalLines)
		if rootPct > maxRootLinePct {
			t.Fatalf("root package main has %d/%d production lines (%.2f%%, budget <= %.0f%%)", rootLines, totalLines, rootPct, maxRootLinePct)
		}
	}
}

func TestArch09_GoModDirectSQLiteAndInternalLayering(t *testing.T) {
	raw, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	foundSQLite := false
	for idx, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "modernc.org/sqlite ") || strings.HasPrefix(trim, "modernc.org/sqlite\t") {
			foundSQLite = true
			if strings.Contains(trim, "// indirect") {
				t.Fatalf("go.mod:%d marks modernc.org/sqlite as // indirect; must be a direct dependency", idx+1)
			}
		}
	}
	if !foundSQLite {
		t.Fatal("go.mod missing direct require for modernc.org/sqlite")
	}

	const minInternalSubpkgs = 8
	subpkgSet := make(map[string]struct{})
	err = filepath.WalkDir("internal", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		dir := filepath.ToSlash(filepath.Dir(filepath.Clean(path)))
		if dir != "internal" && strings.HasPrefix(dir, "internal/") {
			subpkgSet[dir] = struct{}{}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	subpkgs := make([]string, 0, len(subpkgSet))
	for dir := range subpkgSet {
		subpkgs = append(subpkgs, dir)
	}
	sort.Strings(subpkgs)
	if len(subpkgs) < minInternalSubpkgs {
		t.Fatalf("internal/ has %d subpackages (want >= %d): %v", len(subpkgs), minInternalSubpkgs, subpkgs)
	}
}

func TestArch10_NoRawHTTPErrorInProd(t *testing.T) {
	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		ast.Inspect(pf.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Error" {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "http" {
				return true
			}
			pos := pf.fset.Position(call.Pos())
			violations = append(violations, fmt.Sprintf("%s:%d raw http.Error(...) call (use writeAPIError)", pf.relPath, pos.Line))
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("raw http.Error calls found in production code (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func extractAuditedWritePaths(t *testing.T, files []parsedProdFile) map[string]bool {
	t.Helper()
	paths := make(map[string]bool)
	for _, pf := range files {
		if pf.relPath != "routes_audit.go" {
			continue
		}
		for _, decl := range pf.file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if name.Name != "auditedWrites" || i >= len(vs.Values) {
						continue
					}
					cl, ok := vs.Values[i].(*ast.CompositeLit)
					if !ok {
						continue
					}
					for _, elt := range cl.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						if s, ok := stringLiteralValue(kv.Key); ok {
							paths[s] = true
						}
					}
				}
			}
		}
	}
	if len(paths) == 0 {
		t.Fatal("failed to parse auditedWrites map from routes_audit.go")
	}
	return paths
}

func astNodeCallsRecordAudit(node ast.Node, funcsByName map[string][]*ast.FuncDecl, depth int, seen map[string]bool) bool {
	if node == nil || depth < 0 {
		return false
	}
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		target := callExprTargetName(call)
		if target == "" {
			return true
		}
		if target == "recordAudit" || target == "RecordAudit" || target == "AuditSettled" {
			found = true
			return false
		}
		if depth > 0 && !seen[target] {
			if cands := funcsByName[target]; len(cands) > 0 {
				seen[target] = true
				for _, fn := range cands {
					if astNodeCallsRecordAudit(fn.Body, funcsByName, depth-1, seen) {
						found = true
						return false
					}
				}
			}
		}
		return true
	})
	return found
}

func handlerExprHasAudit(expr ast.Expr, funcsByName map[string][]*ast.FuncDecl) bool {
	switch e := expr.(type) {
	case *ast.FuncLit:
		return astNodeCallsRecordAudit(e.Body, funcsByName, 3, map[string]bool{})
	case *ast.SelectorExpr:
		for _, fn := range funcsByName[e.Sel.Name] {
			if astNodeCallsRecordAudit(fn.Body, funcsByName, 3, map[string]bool{}) {
				return true
			}
		}
	case *ast.Ident:
		for _, fn := range funcsByName[e.Name] {
			if astNodeCallsRecordAudit(fn.Body, funcsByName, 3, map[string]bool{}) {
				return true
			}
		}
	case *ast.CallExpr:
		for _, arg := range e.Args {
			if handlerExprHasAudit(arg, funcsByName) {
				return true
			}
		}
	}
	return false
}

func astNodeAcceptsMutation(node ast.Node, funcsByName map[string][]*ast.FuncDecl, depth int) bool {
	if node == nil {
		return false
	}
	acceptsMut := false
	onlyGET := false
	ast.Inspect(node, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == "http" {
				switch x.Sel.Name {
				case "MethodPost", "MethodPut", "MethodDelete", "MethodPatch":
					acceptsMut = true
				case "MethodGet":
					onlyGET = true
				}
			}
		case *ast.BasicLit:
			if s, ok := stringLiteralValue(x); ok {
				switch s {
				case "POST", "PUT", "DELETE", "PATCH":
					acceptsMut = true
				}
			}
		case *ast.CallExpr:
			name := callExprTargetName(x)
			if name == "handleGET" {
				onlyGET = true
				return false
			}
			if depth > 0 {
				if strings.HasPrefix(strings.ToLower(name), "handle") {
					for _, fn := range funcsByName[name] {
						if astNodeAcceptsMutation(fn.Body, funcsByName, depth-1) {
							acceptsMut = true
						} else {
							onlyGET = true
						}
					}
				}
			}
		}
		return true
	})
	if acceptsMut {
		return true
	}
	return !onlyGET
}

func handlerExprIsMutating(pattern string, expr ast.Expr, funcsByName map[string][]*ast.FuncDecl) bool {
	if strings.HasPrefix(pattern, "GET ") || strings.HasPrefix(pattern, "HEAD ") {
		return false
	}
	if strings.HasPrefix(pattern, "POST ") || strings.HasPrefix(pattern, "PUT ") ||
		strings.HasPrefix(pattern, "DELETE ") || strings.HasPrefix(pattern, "PATCH ") {
		return true
	}
	switch e := expr.(type) {
	case *ast.FuncLit:
		return astNodeAcceptsMutation(e.Body, funcsByName, 1)
	case *ast.SelectorExpr:
		for _, fn := range funcsByName[e.Sel.Name] {
			if astNodeAcceptsMutation(fn.Body, funcsByName, 1) {
				return true
			}
		}
	case *ast.Ident:
		for _, fn := range funcsByName[e.Name] {
			if astNodeAcceptsMutation(fn.Body, funcsByName, 1) {
				return true
			}
		}
	case *ast.CallExpr:
		if callExprTargetName(e) == "controlPost" {
			return true
		}
		for _, arg := range e.Args {
			if handlerExprIsMutating(pattern, arg, funcsByName) {
				return true
			}
		}
	}
	return false
}

func TestArch11_AllMutatingRoutesAudited(t *testing.T) {
	files := loadProdGoFiles(t)
	auditedPaths := extractAuditedWritePaths(t, files)

	funcsByName := make(map[string][]*ast.FuncDecl)
	for _, pf := range files {
		for _, decl := range pf.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil {
				continue
			}
			funcsByName[fn.Name.Name] = append(funcsByName[fn.Name.Name], fn)
		}
	}

	// Explicitly read-only, token-issuance, ephemeral measurement, or local UI walk-test routes
	// that do not alter router/network/storage configuration.
	nonConfigPostExempt := map[string]bool{
		"/":                                    true,
		"/api/v1/health":                       true, // read-only health check
		"/api/v1/telemetry":                    true, // read-only telemetry snapshot
		"/api/v1/floorplan/pins":               true, // read-only floorplan pins
		"/api/v1/ping":                         true, // read-only latency probe
		"/api/v1/auth/login":                   true, // session cookie issuance (rate-limited)
		"/api/v1/tools/confirm":                true, // issues confirmation challenge token
		"/api/v1/control/prepare":              true, // issues control confirmation ticket
		"/api/v1/lan-speed/up":                 true, // ephemeral LAN upload speed measurement
		"/api/v1/speedtest":                    true, // active WAN speed measurement
		"/api/v1/proxy-speedtest":              true, // active proxy speed measurement
		"/api/v1/mihomo/delay":                 true, // latency probe
		"/api/v1/ip-vendors/scan":              true, // passive TLS vendor scan
		"/api/v1/autopilot/probe":              true, // manual autopilot health probe
		"/api/v1/system/ota":                   true, // read-only firmware update check
		"/api/v1/floorplan/surveys/capture":    true, // floorplan Wi-Fi walk-test capture
		"/api/v1/floorplan/surveys/mark-moved": true, // floorplan walk-test stale marker
	}

	var violations []string
	for _, pf := range files {
		ast.Inspect(pf.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "HandleFunc" {
				return true
			}
			rawPattern, ok := stringLiteralValue(call.Args[0])
			if !ok {
				return true
			}
			routePath := rawPattern
			if idx := strings.IndexByte(rawPattern, ' '); idx > 0 {
				routePath = rawPattern[idx+1:]
			}
			if nonConfigPostExempt[routePath] {
				return true
			}
			if !handlerExprIsMutating(rawPattern, call.Args[1], funcsByName) {
				return true
			}
			if auditedPaths[routePath] || handlerExprHasAudit(call.Args[1], funcsByName) {
				return true
			}
			pos := pf.fset.Position(call.Pos())
			violations = append(violations, fmt.Sprintf("%s:%d mutating route %q is neither in auditedWrites nor calls recordAudit", pf.relPath, pos.Line, rawPattern))
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("unaudited mutating routes found (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func isJSONUnmarshalCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Unmarshal" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "json"
}

func TestArch12_NoDiscardedJSONUnmarshal(t *testing.T) {
	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		ast.Inspect(pf.file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range node.Rhs {
					if !isJSONUnmarshalCall(rhs) {
						continue
					}
					if i < len(node.Lhs) {
						if id, ok := node.Lhs[i].(*ast.Ident); ok && id.Name == "_" {
							pos := pf.fset.Position(node.Pos())
							violations = append(violations, fmt.Sprintf("%s:%d silent discard `_ = json.Unmarshal(...)`", pf.relPath, pos.Line))
						}
					}
				}
			case *ast.ExprStmt:
				if isJSONUnmarshalCall(node.X) {
					pos := pf.fset.Position(node.Pos())
					violations = append(violations, fmt.Sprintf("%s:%d unchecked call `json.Unmarshal(...)`", pf.relPath, pos.Line))
				}
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("discarded json.Unmarshal error(s) found in production code (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func isAPIErrorWriteCall(call *ast.CallExpr, pkgDir string) bool {
	if len(call.Args) < 3 {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name == "writeAPIError" || (pkgDir == "internal/httpx" && fun.Name == "WriteAPIError")
	case *ast.SelectorExpr:
		pkg, ok := fun.X.(*ast.Ident)
		return ok && pkg.Name == "httpx" && fun.Sel.Name == "WriteAPIError"
	default:
		return false
	}
}

func isCanonicalErrorCodeExpr(expr ast.Expr, pkgDir string) bool {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := e.X.(*ast.Ident)
		return ok && pkg.Name == "httpx" && strings.HasPrefix(e.Sel.Name, "Code") && e.Sel.Name != "CodeForStatus"
	case *ast.CallExpr:
		switch fun := e.Fun.(type) {
		case *ast.Ident:
			return fun.Name == "apiErrorCodeForStatus" || (pkgDir == "internal/httpx" && fun.Name == "CodeForStatus")
		case *ast.SelectorExpr:
			pkg, ok := fun.X.(*ast.Ident)
			return ok && pkg.Name == "httpx" && fun.Sel.Name == "CodeForStatus"
		}
	case *ast.Ident:
		if pkgDir == "internal/httpx" && strings.HasPrefix(e.Name, "Code") && e.Name != "CodeForStatus" {
			return true
		}
		return true
	}
	return false
}

func funcAssignsStringLiteralToIdent(fn *ast.FuncDecl, identName string) (token.Pos, string, bool) {
	if fn == nil || fn.Body == nil || identName == "" {
		return token.NoPos, "", false
	}
	var badPos token.Pos
	var badLit string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if badPos.IsValid() {
			return false
		}
		switch node := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range node.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || id.Name != identName || i >= len(node.Rhs) {
					continue
				}
				if val, ok := stringLiteralValue(node.Rhs[i]); ok {
					badPos = node.Rhs[i].Pos()
					badLit = val
					return false
				}
			}
		case *ast.ValueSpec:
			for i, id := range node.Names {
				if id.Name != identName || i >= len(node.Values) {
					continue
				}
				if val, ok := stringLiteralValue(node.Values[i]); ok {
					badPos = node.Values[i].Pos()
					badLit = val
					return false
				}
			}
		}
		return true
	})
	return badPos, badLit, badPos.IsValid()
}

func TestArch13_APIErrorCodesUseConstants(t *testing.T) {
	var violations []string
	for _, pf := range loadProdGoFiles(t) {
		for _, decl := range pf.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !isAPIErrorWriteCall(call, pf.pkgDir) {
					return true
				}
				codeArg := call.Args[2]
				pos := pf.fset.Position(codeArg.Pos())
				if lit, ok := codeArg.(*ast.BasicLit); ok {
					violations = append(violations, fmt.Sprintf("%s:%d raw literal %s in API error code (use httpx.Code*)", pf.relPath, pos.Line, lit.Value))
					return true
				}
				if !isCanonicalErrorCodeExpr(codeArg, pf.pkgDir) {
					violations = append(violations, fmt.Sprintf("%s:%d non-canonical error code expression (use httpx.Code* or httpx.CodeForStatus)", pf.relPath, pos.Line))
					return true
				}
				if id, ok := codeArg.(*ast.Ident); ok && !(pf.pkgDir == "internal/httpx" && strings.HasPrefix(id.Name, "Code")) {
					if badPos, badLit, hasLit := funcAssignsStringLiteralToIdent(fn, id.Name); hasLit {
						bpos := pf.fset.Position(badPos)
						violations = append(violations, fmt.Sprintf("%s:%d variable %q assigned raw string literal %q before API error write at line %d", pf.relPath, bpos.Line, id.Name, badLit, pos.Line))
					}
				}
				return true
			})
		}
	}
	if len(violations) > 0 {
		t.Fatalf("raw or non-canonical API error codes found in production code (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}
