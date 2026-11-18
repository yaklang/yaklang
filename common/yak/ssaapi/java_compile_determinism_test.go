package ssaapi_test

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// javaDeterminismFixture mirrors the shape of the files that flip between runs
// on the core project: packages whose classes reference each other across
// packages (static helpers, constructors, interfaces) and a dynamic
// Class.forName use. A file whose cross-package lookups miss at build time
// degrades to Undefined member accesses, which is the drift this test hunts.
func javaDeterminismFixture() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("shop/api/Api.java", `package shop.api;
import shop.model.Order;
public interface Api {
	String quote(Order order);
}`)
	for p := 0; p < 4; p++ {
		for i := 0; i < 3; i++ {
			vf.AddFile(
				fmt.Sprintf("shop/model/M%d_%d.java", p, i),
				fmt.Sprintf(`package shop.model;
import shop.util.Types;
import shop.api.Api;
import java.util.HashMap;
public class M%d_%d {
	private final String name;
	private final long amount;
	private final Api api;
	public M%d_%d(String name, long amount, Api api) {
		this.name = name;
		this.amount = amount;
		this.api = api;
	}
	public String describe(Order order) {
		return name + ":" + amount + ":" + Types.normalize(order) + ":" + api.quote(order);
	}
	public String load(String className) throws Exception {
		Class<?> kind = Class.forName(className);
		return kind.getName() + Types.suffix();
	}
	public Object newMap() {
		return new HashMap();
	}
}`, p, i, p, i),
			)
		}
	}
	vf.AddFile("shop/model/Order.java", `package shop.model;
import shop.util.Types;
public class Order {
	private final String id;
	private final String tenant;
	public Order(String id, String tenant) {
		this.id = id;
		this.tenant = tenant;
	}
	public String label() {
		return Types.prefix() + id + tenant;
	}
}`)
	vf.AddFile("shop/util/Types.java", `package shop.util;
import shop.model.Order;
public class Types {
	public static String prefix() {
		return "o:";
	}
	public static String suffix() {
		return ":s";
	}
	public static String normalize(Order order) {
		return order == null ? "" : order.label();
	}
}`)
	vf.AddFile("shop/util/Registry.java", `package shop.util;
import shop.model.M0_0;
import shop.model.M1_1;
public class Registry {
	public static String describe(String input) {
		M0_0 first = new M0_0(input, 1L, null);
		M1_1 second = new M1_1(input, 2L, null);
		return first.describe(null) + second.describe(null);
	}
}`)
	return vf
}

// countUndefinedPerFile returns per-source-hash Undefined instruction counts for
// one compiled program.
func countUndefinedPerFile(t *testing.T, programName string) map[string]int {
	t.Helper()
	rows, err := ssadb.GetDB().Raw(`
select c.source_code_hash, count(*)
from ir_codes c
where c.program_name = ? and c.opcode_name = 'Undefined'
group by c.source_code_hash`, programName).Rows()
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	return scanCountByKey(t, rows)
}

func countUndefinedNamedPerFile(t *testing.T, programName, instructionName string) map[string]int {
	t.Helper()
	rows, err := ssadb.GetDB().Raw(`
select s.file_name, count(*)
from ir_codes c
join ir_sources s on s.source_code_hash = c.source_code_hash and s.program_name = c.program_name
where c.program_name = ? and c.opcode_name = 'Undefined' and c.name = ?
group by s.file_name`, programName, instructionName).Rows()
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	return scanCountByKey(t, rows)
}

func scanCountByKey(t *testing.T, rows *sql.Rows) map[string]int {
	t.Helper()
	out := make(map[string]int)
	for rows.Next() {
		var key string
		var count int
		require.NoError(t, rows.Scan(&key, &count))
		out[key] = count
	}
	require.NoError(t, rows.Err())
	return out
}

// fileHashByName maps a source file name to its IR source hash for one program,
// so counts can be compared across compilations that assign fresh hashes.
func fileHashByName(t *testing.T, programName string) map[string]string {
	t.Helper()
	rows, err := ssadb.GetDB().Raw(
		`select source_code_hash, file_name from ir_sources where program_name = ?`, programName).Rows()
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	out := make(map[string]string)
	for rows.Next() {
		var hash, name string
		require.NoError(t, rows.Scan(&hash, &name))
		out[name] = hash
	}
	require.NoError(t, rows.Err())
	return out
}

// TestJavaCompileUndefinedCountsAreStable compiles one Java fixture repeatedly
// with the production unit scheduler and requires the same Undefined count for
// every file. Undefined counts are the smallest observable shape of the drift
// seen on the core project, where a file that cannot resolve its imports at
// build time turns almost every member access into Undefined and which files
// that happens to changes per run.
//
// This fixture is small enough to fit one plan batch, so it does not reproduce
// the core-project drift (6 rounds are identical today). It guards the coarse
// shape: a change that makes per-file resolution depend on scheduling shows up
// here within seconds instead of only in a 10-minute full scan.
func TestJavaCompileUndefinedCountsAreStable(t *testing.T) {
	concurrency := 8
	rounds := 6
	var reference map[string]int
	for round := 0; round < rounds; round++ {
		programName := uuid.NewString()
		t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })
		_, err := ssaapi.ParseProjectWithFS(javaDeterminismFixture(),
			ssaapi.WithLanguage(ssaconfig.JAVA),
			ssaconfig.WithCompileConcurrency(concurrency),
			ssaconfig.WithSetProgramName(programName),
		)
		require.NoError(t, err, "round %d compile failed", round)

		hashes := fileHashByName(t, programName)
		counts := countUndefinedPerFile(t, programName)
		mapConstructors := countUndefinedNamedPerFile(t, programName, "HashMap-constructor")
		for p := 0; p < 4; p++ {
			for i := 0; i < 3; i++ {
				name := fmt.Sprintf("M%d_%d.java", p, i)
				require.Equal(t, 1, mapConstructors[name],
					"HashMap placeholder must keep its own call-site file in round %d", round)
			}
		}
		byName := make(map[string]int, len(hashes))
		for name, hash := range hashes {
			byName[name] = counts[hash]
		}
		if reference == nil {
			reference = byName
			continue
		}
		require.Equal(t, reference, byName,
			"round %d compiled different IR than round 0 (concurrency=%d)", round, concurrency)
	}
	require.NotEmpty(t, reference)
}
