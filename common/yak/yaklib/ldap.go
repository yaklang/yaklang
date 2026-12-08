package yaklib

import (
	"github.com/yaklang/yaklang/common/utils/bruteutils"
)

// ldap structs returned to scripts by ldap.Login and the returned *ldap.Conn.
//
//yak:reflect-keep type:github.com/go-ldap/ldap.Conn # returned by ldap.Login
//yak:reflect-keep type:github.com/go-ldap/ldap.AddRequest # Conn.Add
//yak:reflect-keep type:github.com/go-ldap/ldap.ModifyRequest # Conn.Modify
//yak:reflect-keep type:github.com/go-ldap/ldap.SearchResult # Conn.Search
var LdapExports = map[string]interface{}{
	"Login": bruteutils.LdapLogin,

	"port":     bruteutils.Ldap_Port,
	"username": bruteutils.Ldap_Username,
	"password": bruteutils.Ldap_Password,
}
