package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"kvstore/internal/cells"
	"kvstore/internal/db"
	"kvstore/internal/exec"
	"kvstore/internal/parser"
)

func main() {
	d := &db.DB{}
	if err := d.Open(); err != nil {
		fmt.Fprintln(os.Stderr, "failed to open store:", err)
		os.Exit(1)
	}
	defer d.Close()

	fmt.Println("kvstore REPL - enter SQL statements, \\q to quit")
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("kv> ")
		if !in.Scan() {
			fmt.Println()
			break
		}
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		if line == "\\q" || line == "quit" || line == "exit" {
			break
		}
		run(d, strings.TrimSuffix(line, ";"))
	}
}

func run(d *db.DB, sql string) {
	p := parser.NewParser(sql)
	stmt, err := p.ParseStmt()
	if err != nil {
		fmt.Fprintln(os.Stderr, "parse error:", err)
		return
	}

	res, err := exec.ExecStmt(d, stmt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return
	}

	printResult(res)
}

func printResult(res exec.SQLResult) {
	if len(res.Header) == 0 {
		fmt.Printf("%d row(s) affected\n", res.Updated)
		return
	}

	fmt.Println(strings.Join(res.Header, " | "))
	for _, row := range res.Values {
		vals := make([]string, len(row))
		for i, c := range row {
			vals[i] = formatCell(c)
		}
		fmt.Println(strings.Join(vals, " | "))
	}
	fmt.Printf("%d row(s)\n", len(res.Values))
}

func formatCell(c cells.Cell) string {
	switch c.Type {
	case cells.TypeI64:
		return strconv.FormatInt(c.I64, 10)
	case cells.TypeStr:
		return string(c.Str)
	default:
		return "?"
	}
}
