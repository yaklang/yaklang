package yakgit

// Second-hop go-git values: these are returned by methods of the first-hand
// object model (Commit/Tree/Change/Patch) instead of the export table itself.
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing.Hash
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing.ObjectType

// go-git object-model iterators/collections returned by Commit.Tree, Tree.Diff,
// File.Contents and FileStat lookups.
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Tree
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.File
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileIter
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileStat
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileStats
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Changes

// merkletrie diff actions returned by Change.Action.
//yak:reflect-keep type:github.com/go-git/go-git/v5/utils/merkletrie.Action

// openpgp entities and packets reachable from Commit.Verify.
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Entity
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Identity
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Key
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Subkey
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp/packet.Config
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp/packet.Signature

var Exports = map[string]any{
	"SetProxy": SetProxy,

	"RevParse":        RevParse,
	"HeadHash":        GetHeadHash,
	"HeadBranch":      GetHeadBranch,
	"HeadBranchRange": GetBranchRange,
	"ParentHash":      GetParentCommitHash,
	"Glance":          Glance,
	"Branch":          GetAllBranches,
	"Blame":           Blame,
	"BlameCommit":     BlameWithCommit,

	// githack
	"GitHack":       GitHack,
	"Clone":         Clone,
	"Pull":          pull,
	"Fetch":         fetch,
	"Checkout":      checkout,
	"IterateCommit": EveryCommit,

	"FileSystemFromCommit":          FromCommit,
	"FileSystemFromCommits":         FromCommits,
	"FileSystemFromCommitRange":     FromCommitRange,
	"FileSystemFromCommitDateRange": FileSystemFromCommitDateRange,
	"FileSystemCurrentWeek":         FileSystemCurrentWeek,
	"FileSystemLastSevenDay":        FileSystemLastSevenDay,
	"FileSystemCurrentDay":          FileSystemCurrentDay,
	"FileSystemCurrentMonth":        FileSystemCurrentMonth,
	"FileSystemFromDate":            FileSystemFromDate,
	"FileSystemFromMonth":           FileSystemFromMonth,

	"auth":           WithUsernamePassword,
	"context":        WithContext,
	"depth":          WithDepth,
	"recursive":      WithRecuriveSubmodule,
	"remote":         WithRemote,
	"force":          WithForce,
	"verify":         WithVerifyTLS,
	"checkoutCreate": WithCheckoutCreate,
	"checkoutForce":  WithCheckoutForce,
	"checkoutKeep":   WithCheckoutKeep,
	"noFetchTags":    WithNoFetchTags,
	"fetchAllTags":   WithFetchAllTags,
	"branch":         WithBranch,
	"singleBranch":   WithSingleBranch,

	// inspect
	"handleCommit":    WithHandleGitCommit,
	"filterCommit":    WithFilterGitCommit,
	"handleReference": WithHandleGitReference,
	"filterReference": WithFilterGitReference,

	"threads":           WithThreads,
	"useLocalGitBinary": WithUseLocalGitBinary,
	"httpOpts":          WithHTTPOptions,

	// SSH 选项
	"withPrivateKey":            WithPrivateKey,
	"withPrivateKeyContent":     WithPrivateKeyContent,
	"withInsecureIgnoreHostKey": WithInsecureIgnoreHostKey,
}
