package cli

import "fmt"

var Prompt = `
Commands:
	- help
	- invite <type> <num> <quota>
	- token <user-id>
	- root <password>
	- balance-bonus [--apply | --undo]   (version 19.18: +20% on balances, once)
`

func Help() {
	fmt.Println(fmt.Sprintf("%s", Prompt))
}
