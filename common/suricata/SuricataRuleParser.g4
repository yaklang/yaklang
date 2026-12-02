parser grammar SuricataRuleParser;

options {
    tokenVocab=SuricataRuleLexer;
}

rules : rule* EOF;
rule : act=ID proto=ID srcAddr=address srcPort=port ('->' | '<>' | '=>') dstAddr=address dstPort=port params;

/* parse address */
address
    : 'any'
    | Dollar ID
    | ipv4
    | ipv6
    | '[' address (Comma address)* ']'
    | Negative address
    ;
ipv4: INT '.' INT '.' INT '.' INT ('/' INT)? ;

/* ipv6 */
ipv6
    : ( ipv6full | ipv6compact ) ( '/' INT )?
    ;
ipv6full
    : ipv6block Colon ipv6block Colon ipv6block Colon ipv6block Colon ipv6block Colon ipv6block Colon ipv6block Colon ipv6block
    ;
ipv6compact
    : ipv6part '::' ipv6part
    ;
ipv6part
    : (ipv6block (Colon ipv6block)*)?
    ;
ipv6block
    : HEX
    | INT
    ;

/* ports */
port
    : 'any'
    | Dollar ID
    | INT (Colon INT?)?
    | Colon INT
    | '[' port (Comma port)* ']'
    | Negative port
    ;

/* rules configuration */
params: ParamStart param ( ParamSep param? )* ParamEnd;
param
    : ParamCommonString ( ParamColon setting )?
    ;
setting
    : QuotedString
    | NonQuotedString QuotedString?
    ;