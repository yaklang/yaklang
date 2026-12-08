package yaklib

import (
	"github.com/yaklang/yaklang/common/utils/bruteutils"
)

// ldap structs returned to scripts by ldap.Login and the returned *ldap.Conn:
// Conn.Add, Conn.Modify and Conn.Search.
//yak:reflect-keep type:github.com/go-ldap/ldap.Conn
//yak:reflect-keep type:github.com/go-ldap/ldap.AddRequest
//yak:reflect-keep type:github.com/go-ldap/ldap.ModifyRequest
//yak:reflect-keep type:github.com/go-ldap/ldap.SearchResult

var LdapExports = map[string]interface{}{
	"Login": bruteutils.LdapLogin,

	"port":     bruteutils.Ldap_Port,
	"username": bruteutils.Ldap_Username,
	"password": bruteutils.Ldap_Password,
}
