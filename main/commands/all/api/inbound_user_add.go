package api

import (
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/xtls/xray-core/common/protocol"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	handlerService "github.com/xtls/xray-core/app/proxyman/command"
	cserial "github.com/xtls/xray-core/common/serial"

	"github.com/xtls/xray-core/proxy/shadowsocks"
	"github.com/xtls/xray-core/proxy/shadowsocks_2022"
	"github.com/xtls/xray-core/proxy/trojan"
	"github.com/xtls/xray-core/proxy/vless"
	"github.com/xtls/xray-core/proxy/vmess"

	"github.com/xtls/xray-core/main/commands/base"
)

var cmdAddInboundUser = &base.Command{
	CustomFlags: true,
	UsageLine:   "{{.Exec}} api adu [--server=127.0.0.1:8080] <protocol> <tag> <level> <email> <account_json|file_path>",
	Short:       "Add a user to an inbound",
	Long: `
Add a user to an inbound using AddUserOperation.
Arguments:
	-s, -server
		The API server address. Default 127.0.0.1:8080
	-t, -timeout
		Timeout seconds to call API. Default 3
	<protocol>
		The protocol of the inbound (vmess, vless, trojan, shadowsocks, shadowsocks-2022).
	<tag>
		The tag of the inbound to which the user will be added.
	<level>
		The user level (uint32).
	<email>
		The email of the user.
	<account_json|file_path>
		The protocol-specific account configuration in JSON format.
		Can be a raw JSON string, a file path (e.g. account.json), or "stdin:".
Examples:
	{{.Exec}} {{.LongName}} vless my-vless-inbound-tag 0 test@mail.com '{"id": "uuid-here"}'
	{{.Exec}} {{.LongName}} --server=127.0.0.1:8080 trojan my-trojan-inbound-tag 0 test@mail.com '{"password": "password-here"}'
	{{.Exec}} {{.LongName}} --server=127.0.0.1:8080 trojan my-trojan-inbound-tag 0 test@mail.com /path/to/account.json
`,
	Run: executeAddInboundUser,
}

func executeAddInboundUser(cmd *base.Command, args []string) {
	setSharedFlags(cmd)
	cmd.Flag.Parse(args)
	unnamed := cmd.Flag.Args()

	// Backward compatibility:
	if len(unnamed) > 0 {
		legacyMode := true
		for _, arg := range unnamed {
			if _, err := os.Stat(arg); err != nil {
				legacyMode = false
				break
			}
		}
		if legacyMode {
			fmt.Fprintln(os.Stderr, "WARNING: `api adu <inbound config>` is deprecated. Use `api aduc <inbound config>` instead.")
			addInboundUsersFromConfig(cmd) // aduc
			return
		}
	}

	if len(unnamed) != 5 {
		base.Fatalf("usage: %s", cmd.UsageLine)
	}

	protoName := unnamed[0]
	tag := unnamed[1]
	levelUint, err := strconv.ParseUint(unnamed[2], 10, 32)
	if err != nil {
		base.Fatalf("invalid level: %s", err)
	}
	level := uint32(levelUint)
	email := unnamed[3]
	targetArg := unnamed[4]

	var accountBytes []byte

	if targetArg == "stdin:" {
		r, err := loadArg(targetArg)
		if err != nil {
			base.Fatalf("failed to load stdin: %s", err)
		}
		accountBytes, err = io.ReadAll(r)
		if err != nil {
			base.Fatalf("failed to read stdin: %s", err)
		}
	} else if _, err := os.Stat(targetArg); err == nil {
		r, err := loadArg(targetArg)
		if err != nil {
			base.Fatalf("failed to load file %s: %s", targetArg, err)
		}
		accountBytes, err = io.ReadAll(r)
		if err != nil {
			base.Fatalf("failed to read file %s: %s", targetArg, err)
		}
	} else {
		accountBytes = []byte(targetArg)
	}

	var account proto.Message

	switch protoName {
	case "vmess":
		account = &vmess.Account{}
	case "vless":
		account = &vless.Account{}
	case "trojan":
		account = &trojan.Account{}
	case "shadowsocks":
		account = &shadowsocks.Account{}
	case "shadowsocks-2022":
		account = &shadowsocks_2022.Account{}
	default:
		base.Fatalf("unsupported protocol: %s", protoName)
	}

	if err := protojson.Unmarshal(accountBytes, account); err != nil {
		base.Fatalf("failed to parse account JSON: %s", err)
	}

	conn, ctx, close := dialAPIServer()
	defer close()
	client := handlerService.NewHandlerServiceClient(conn)

	_, err = client.AlterInbound(ctx, &handlerService.AlterInboundRequest{
		Tag: tag,
		Operation: cserial.ToTypedMessage(
			&handlerService.AddUserOperation{
				User: &protocol.User{
					Level:   level,
					Email:   email,
					Account: cserial.ToTypedMessage(account),
				},
			}),
	})

	if err != nil {
		base.Fatalf("failed to add user: %s", err)
	}
	fmt.Printf("User %s added to inbound %s.\n", email, tag)
}
