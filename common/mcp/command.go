package mcp

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/mcp/stdio"
	"github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// legacyMCPToolSetOptions builds enable/disable options for legacy MCP tool sets.
// When toolSets is empty, DefaultMCPToolSets are enabled unless enableAll is true.
func legacyMCPToolSetOptions(toolSets, disableToolSets []string, enableAll bool) ([]McpServerOption, error) {
	opts := make([]McpServerOption, 0, len(toolSets)+len(disableToolSets)+1)
	if len(toolSets) == 0 {
		if enableAll {
			opts = append(opts, WithEnableAllToolSets())
		} else {
			opts = append(opts, WithEnableDefaultToolSets())
		}
	} else {
		for _, toolSet := range toolSets {
			opts = append(opts, WithEnableToolSet(toolSet))
		}
	}
	for _, toolSet := range disableToolSets {
		opts = append(opts, WithDisableToolSet(toolSet))
	}
	return opts, nil
}

var MCPCommandUsage = `Start a mcp server for providing mcp service.

By default only commonly used ToolSets are enabled (` + fmt.Sprintf("%d tools across %d sets", DefaultMCPToolCount(), len(DefaultMCPToolSets)) + `). Use --enable-all to expose every registered set.

Default ToolSets: ` + strings.Join(DefaultMCPToolSets, ", ") + `

Optional ToolSets (enable with -t): ` + strings.Join(OptionalMCPToolSets, ", ") + `

All ToolSets: ` + strings.Join(AllMCPToolSetNames(), ", ") + `

web_fuzzer (legacy set name http_fuzzer) includes standalone HTTP, saved tabs, groups, Sequences and task history.
CLI uses Headless mode. Saved tabs and Sequences run in the engine without Yakit.
Only Sequence focus requires an Interactive server with a connected editor.

Available ResourceSets: codec`

var MCPCommand = &cli.Command{
	Name:  "mcp",
	Usage: MCPCommandUsage,
	Flags: []cli.Flag{
		cli.StringFlag{Name: "transport", Usage: "transport protocol, e.g. sse/stdio/streamable_http", Value: "stdio"},
		cli.StringFlag{Name: "host", Usage: "if transport is http-based, listen host", Value: "localhost"},
		cli.IntFlag{Name: "port", Usage: "if transport is http-based, listen port", Value: 11432},
		cli.StringFlag{Name: "t,tool", Usage: "enable tool sets, split by ',' (overrides default core sets unless empty with --enable-all)"},
		cli.StringFlag{Name: "dt,disable-tool", Usage: "disable tool sets, split by ','"},
		cli.BoolFlag{Name: "enable-all", Usage: "enable every registered tool set instead of the default core sets"},
		cli.StringFlag{Name: "r,resource", Usage: "enable resource sets, split by ','"},
		cli.StringFlag{Name: "dr,disable-resource", Usage: "disable resource sets, split by ','"},
		cli.StringSliceFlag{Name: "script", Usage: "add the dynamic Yak script as a tool to the MCP server"},
		cli.StringFlag{Name: "base-url", Usage: "if transport is http-based, the base url of the MCP server"},
		cli.BoolFlag{Name: "enable-aitool-framework", Usage: "expose built-in aitool-framework tools (fs, ssa, yakscript, etc.)"},
		cli.BoolFlag{Name: "enable-bridge-external-mcp", Usage: "bridge external MCP servers already enabled in AI Agent"},
	},
	Action: func(c *cli.Context) error {
		transport := c.String("transport")
		if transport == "stdio" {
			log.EnableMCPStdioLogging()
			log.SetLevel(log.FatalLevel)
			if !stdio.IsWorker() {
				// Retain protection against incidental output in the supervisor.
				// Tool execution and its standard streams live in the worker;
				// the worker's protocol uses a separate connection, with no dup.
				protocolStdout, restore, err := reserveMCPProtocolStdout()
				if err != nil {
					return utils.Wrap(err, "reserve stdout for MCP stdio supervisor")
				}
				defer func() {
					if err := restore(); err != nil {
						_, _ = fmt.Fprintf(os.Stderr, "restore stdout after MCP stdio: %v\n", err)
					}
				}()
				executable, err := os.Executable()
				if err != nil {
					return utils.Wrap(err, "resolve MCP worker executable")
				}
				ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
				defer stop()
				// Reusing argv preserves every CLI option for both yak mcp and
				// the standalone MCP binary, regardless of its executable name.
				if err := stdio.Run(ctx, exec.Command(executable, os.Args[1:]...), os.Stdin, protocolStdout, os.Stderr); err != nil {
					// Run already attempted a protocol failure response. Do not let
					// the CLI log.Fatal/panic path block again on a full stderr pipe.
					return cli.NewExitError("", 1)
				}
				return nil
			}
		}

		yakit.CallPostInitDatabase()
		if err := syncCommandLineMCPProjectDatabase(); err != nil {
			return err
		}

		var err error
		host := c.String("host")
		port := c.Int("port")
		tool, disableTool := c.String("tool"), c.String("disable-tool")
		script := c.StringSlice("script")
		baseURL := c.String("base-url")
		enableAIToolFramework := c.Bool("enable-aitool-framework")
		enableBridgeExternalMCP := c.Bool("enable-bridge-external-mcp")
		enableAllToolSets := c.Bool("enable-all")
		toolSets := lo.FilterMap(strings.Split(tool, ","), func(item string, _ int) (string, bool) {
			item = strings.TrimSpace(item)
			return item, item != ""
		})
		disableToolSets := lo.FilterMap(strings.Split(disableTool, ","), func(item string, _ int) (string, bool) {
			item = strings.TrimSpace(item)
			return item, item != ""
		})
		resource, disableResource := c.String("resource"), c.String("disable-resource")
		if resource == "" && !enableAllToolSets && len(toolSets) == 0 {
			resource = strings.Join(DefaultMCPResourceSets, ",")
		}
		resourceSets := lo.FilterMap(strings.Split(resource, ","), func(item string, _ int) (string, bool) {
			item = strings.TrimSpace(item)
			return item, item != ""
		})
		disableResourceSets := lo.FilterMap(strings.Split(disableResource, ","), func(item string, _ int) (string, bool) {
			item = strings.TrimSpace(item)
			return item, item != ""
		})

		opts := []McpServerOption{
			WithMode(ModeHeadless),
			WithDatabaseProvider(consts.GetGormProfileDatabase, consts.GetGormProjectDatabase),
		}
		legacyOpts, legacyErr := legacyMCPToolSetOptions(toolSets, disableToolSets, enableAllToolSets)
		if legacyErr != nil {
			return legacyErr
		}
		opts = append(opts, legacyOpts...)
		for _, resourceSet := range resourceSets {
			opts = append(opts, WithEnableResourceSet(resourceSet))
		}
		for _, resourceSet := range disableResourceSets {
			opts = append(opts, WithDisableResourceSet(resourceSet))
		}
		if len(script) > 0 {
			opts = append(opts, WithDynamicScript(script))
		}

		if enableAIToolFramework {
			db := consts.GetGormProfileDatabase()

			// Built-in framework tools: fs, ssa, yakscript, etc.
			builtinTools := buildinaitools.GetAllToolsDynamically(db)
			if len(builtinTools) > 0 {
				opts = append(opts, WithAITools(builtinTools...))
				log.Infof("loaded %d built-in aitool-framework tools", len(builtinTools))
			}
		}

		if enableBridgeExternalMCP {
			db := consts.GetGormProfileDatabase()
			externalTools, mcpErr := aitool.LoadAllEnabledAIToolsFromMCPServers(db, context.Background())
			if mcpErr != nil {
				log.Warnf("load external mcp tools via bridge failed: %v", mcpErr)
			} else if len(externalTools) > 0 {
				opts = append(opts, WithAITools(externalTools...))
				log.Infof("loaded %d external mcp tools via bridge", len(externalTools))
			}
		}

		// Apply per-tool enable/disable state from the profile DB, matching the
		// behaviour of grpc_mcp.go launchMcpServer.
		disabledTools, dbErr := yakit.GetDisabledMCPClientToolNames(consts.GetGormProfileDatabase())
		if dbErr != nil {
			log.Warnf("mcp command: failed to load disabled tool list from DB: %v", dbErr)
		}
		if len(disabledTools) > 0 {
			opts = append(opts, WithDisabledToolNames(disabledTools))
		}

		s, err := NewMCPServer(opts...)
		if err != nil {
			return err
		}
		switch transport {
		case "stdio":
			defer s.Close()
			// Authenticate only once initialization has succeeded. In particular,
			// the standalone entry point initializes its databases in this action.
			if err := s.ensureLocalClient(); err != nil {
				return err
			}
			conn, err := stdio.DialWorker()
			if err != nil {
				return err
			}
			defer conn.Close()
			return s.ServeStdioWithIO(conn, conn)
		case "sse":
			if port == 0 {
				port = utils.GetRandomAvailableTCPPort()
			}
			hostPort := utils.HostPort(host, port)
			if baseURL == "" {
				baseURL = fmt.Sprintf("http://%s", hostPort)
			}
			log.Infof("start to listen reverse(mcp) on: %s", hostPort)
			log.Infof("mcp server endpoint: %s", baseURL)
			err = s.ServeSSE(hostPort, baseURL)
		case "streamable_http", "streamable-http", "http":
			if port == 0 {
				port = utils.GetRandomAvailableTCPPort()
			}
			hostPort := utils.HostPort(host, port)
			if baseURL == "" {
				baseURL = fmt.Sprintf("http://%s", hostPort)
			}
			log.Infof("start to listen streamable http(mcp) on: %s", hostPort)
			log.Infof("mcp streamable http endpoint: %s/mcp", baseURL)
			err = s.ServeStreamableHTTP(hostPort, baseURL)
		default:
			return utils.Errorf("invalid transport: %v", transport)
		}
		if err != nil {
			return err
		}

		return nil
	},
}

func syncCommandLineMCPProjectDatabase() error {
	project, err := yakit.GetCurrentProject(consts.GetGormProfileDatabase(), yakit.TypeProject)
	if err != nil {
		return utils.Wrap(err, "sync command-line MCP current project")
	}
	databasePath := strings.TrimSpace(project.DatabasePath)
	if databasePath == "" {
		return utils.Error("sync command-line MCP current project: database path is empty")
	}
	consts.SetDefaultYakitProjectDatabaseName(databasePath)
	return consts.SetGormProjectDatabase(databasePath)
}
