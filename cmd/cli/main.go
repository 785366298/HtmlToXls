package main

import (
	"fmt"
	"htmltoxls/internal/args"
	"os"
)

func main() { code, message := args.Run(os.Args[1:], true); fmt.Println(message); os.Exit(code) }
