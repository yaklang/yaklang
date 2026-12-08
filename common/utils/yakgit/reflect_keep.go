package yakgit

// go-git plumbing values returned to scripts by the git export table
// (git.Glance, git.IterateCommit, diff.Diff, ...).
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing.Hash
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing.ObjectType

// go-git object model returned by git.Glance, diff.Diff, Commit.Tree and
// Tree.Diff.
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Commit
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Tree
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.File
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileIter
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileStat
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.FileStats
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Change
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Changes
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Patch

// merkletrie diff actions returned by Change.Action.
//yak:reflect-keep type:github.com/go-git/go-git/v5/utils/merkletrie.Action

// openpgp entities and packets reachable from Commit.Verify.
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Entity
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Identity
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Key
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp.Subkey
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp/packet.Config
//yak:reflect-keep type:github.com/ProtonMail/go-crypto/openpgp/packet.Signature
