parser grammar SuricataRuleParser;

options {
    tokenVocab=SuricataRuleLexer;
}

rules : r+=rule* EOF;
rule : act=ID proto=ID srcAddr=address srcPort=port dir=('->' | '<>' | '=>') dstAddr=address dstPort=port prm=params;

/* parse address */
address
    : anyTok='any'
    | dollar=Dollar env=ID
    | v4=ipv4
    | v6=ipv6
    | '[' items+=address (Comma items+=address)* ']'
    | neg=Negative sub=address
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
    : anyTok='any'
    | dollar=Dollar env=ID
    | p1=INT (colon=Colon p2=INT?)?
    | colon=Colon p2=INT
    | '[' items+=port (Comma items+=port)* ']'
    | neg=Negative sub=port
    ;

/* rules configuration */
params
    : ParamStart
      ParamCommonString ( ParamColon ( QuotedString | NonQuotedString QuotedString? ) )?
      ( ParamSep ( ParamCommonString ( ParamColon ( QuotedString | NonQuotedString QuotedString? ) )? )? )*
      ParamEnd
    ;