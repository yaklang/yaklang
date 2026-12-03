package yakcmds

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// yakitDatabasePath resolves a database name the same way database bootstrap
// does, including the absolute/relative override environment variables.
func yakitDatabasePath(name, envValue string) string {
	if envValue = strings.TrimSpace(envValue); envValue != "" {
		name = envValue
	}
	if filepath.IsAbs(name) {
		return name
	}
	blocks := filepath.SplitList(name)
	parts := append([]string{consts.GetDefaultYakitBaseDir()}, blocks...)
	return filepath.Join(parts...)
}

func defaultProjectDatabasePath() string {
	return yakitDatabasePath(consts.YAK_PROJECT_DATA_DB_NAME, consts.GetProjectDatabaseNameFromEnv())
}

func defaultProfileDatabasePath() string {
	return yakitDatabasePath(consts.YAK_PROFILE_PLUGIN_DB_NAME, consts.GetProfileDatabaseNameFromEnv())
}

func printJSON(value any) {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		log.Errorf("marshal result failed: %v", err)
		return
	}
	fmt.Println(string(raw))
}

var ProjectCommands = []*cli.Command{
	{
		Name:  "profile-export",
		Usage: "Export Yakit Profile Database to File",
		Action: func(c *cli.Context) {
			f := c.String("output")
			if utils.GetFirstExistedPath(f) != "" {
				log.Errorf("path[%s] is existed", f)
				return
			}

			if c.String("type") == "" {
				log.Error("export type cannot be emtpy")
				return
			}
			switch ret := strings.ToLower(c.String("type")); ret {
			case "plugin", "plugins":
				err := yakit.ExportYakScript(consts.GetGormProfileDatabase(), f)
				if err != nil {
					log.Errorf("output failed: %s", err)
				}
			default:
				log.Error("unsupported resource type: " + ret)
				return
			}
		}, Flags: []cli.Flag{
			cli.StringFlag{Name: "output"},
			cli.StringFlag{Name: "type"},
		}},
	{
		Name:  "ai-timeline-clean",
		Usage: "Delete archived AI timeline histories whose session no longer exists (idempotent, FTS-safe)",
		Description: `Only rows whose session_id is absent from ai_sessions_v1, ai_agent_runtimes,
	ai_output_events, ai_session_task_inputs_v2, ai_session_plan_and_execs_v1 and
	ai_trajectories are removed. Close Yakit before running this against a live database.
	The background startup repair uses the same routine once per profile database.`,
		Flags: []cli.Flag{
			cli.StringFlag{Name: "db", Usage: "project database path (default: current Yakit default project DB)"},
			cli.BoolFlag{Name: "dry-run", Usage: "only report orphan rows, delete nothing"},
		},
		Action: func(c *cli.Context) error {
			dbPath := strings.TrimSpace(c.String("db"))
			if dbPath == "" {
				dbPath = defaultProjectDatabasePath()
			}
			if utils.GetFirstExistedFile(dbPath) == "" {
				return fmt.Errorf("project database not found: %s", dbPath)
			}
			db, err := consts.CreateProjectDatabase(dbPath)
			if err != nil {
				return fmt.Errorf("open project database %s failed: %w", dbPath, err)
			}
			defer db.Close()
			result, err := yakit.CleanupOrphanAITimelineHistories(db, yakit.AITimelineOrphanCleanupOptions{DryRun: c.Bool("dry-run")})
			if err != nil {
				return err
			}
			printJSON(result)
			return nil
		},
	},
	{
		Name:  "profile-test-clean",
		Usage: "Remove test/mock artifacts that older unit tests wrote into the profile database (idempotent)",
		Description: `Runs read-only by default: pass --apply to delete. Rules only touch
	ai_yak_tools, ai_forges, ai_stats_entity_hits, mcp_tool_call_histories and
	ai_user_daily_stats with the well-known test prefixes. Close Yakit first.`,
		Flags: []cli.Flag{
			cli.StringFlag{Name: "db", Usage: "profile database path (default: current Yakit profile DB)"},
			cli.BoolFlag{Name: "apply", Usage: "actually delete matched rows (default: dry-run)"},
		},
		Action: func(c *cli.Context) error {
			dbPath := strings.TrimSpace(c.String("db"))
			if dbPath == "" {
				dbPath = defaultProfileDatabasePath()
			}
			if utils.GetFirstExistedFile(dbPath) == "" {
				return fmt.Errorf("profile database not found: %s", dbPath)
			}
			db, err := consts.CreateProfileDatabase(dbPath)
			if err != nil {
				return fmt.Errorf("open profile database %s failed: %w", dbPath, err)
			}
			defer db.Close()
			dryRun := !c.Bool("apply")
			results, err := yakit.CleanupTestArtifacts(db, dryRun)
			if err != nil {
				return err
			}
			yakit.LogTestArtifactCleanupResults(results, dryRun)
			printJSON(map[string]any{
				"database": filepath.Clean(dbPath),
				"dry_run":  dryRun,
				"results":  results,
			})
			return nil
		},
	},
}
