package yakgit

// go-git structs returned to scripts by this export table (git.Glance,
// git.IterateCommit, diff.Diff, ...) plus the openpgp structs reachable from
// object.Commit.Verify.
//
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing.Hash # plumbing.EncodedObject.Hash
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing.ObjectType # plumbing.EncodedObject.Type
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Commit # returned by git.Glance/diff.Diff
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Tree # Commit.Tree
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.File # Commit.File
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileIter # Commit.Files
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileStat # Commit.Stats
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileStats # Commit.Stats
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Change # returned by diff.Diff
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Changes # Tree.Diff
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Patch # returned by diff.Diff
//yak:reflect-keep type:github.com/go-git/go-git/v5/utils/merkletrie.Action # Change.Action
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Entity # Commit.Verify
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Identity # Entity.PrimaryIdentity
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Key # Entity.CertificationKey
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Subkey # Entity.RevokeSubkey
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp/packet.Config # Entity.AddEncryptionSubkey
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp/packet.Signature # Entity.PrimarySelfSignature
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
