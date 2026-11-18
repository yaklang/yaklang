package ssa

import "fmt"

var _ Type = (*Blueprint)(nil)

/// ============= implement type interface

func (c *Blueprint) String() string {
	str := fmt.Sprintf("ClassBluePrint: %s", c.Name)
	return str
}

func (c *Blueprint) PkgPathString() string {
	return ""
}

func (c *Blueprint) RawString() string {
	return ""
}

func (c *Blueprint) GetTypeKind() TypeKind {
	return ClassBluePrintTypeKind
}

func (c *Blueprint) SetMethod(m map[string]*Function) {
	c.NormalMethod = m
}

func (c *Blueprint) AddMethod(key string, fun *Function) {
	c.RegisterNormalMethod(key, fun)
}

func (c *Blueprint) GetMethod() map[string]*Function {
	return c.NormalMethod
}

func (c *Blueprint) SetMethodGetter(f func() map[string]*Function) {
}

func (c *Blueprint) AddFullTypeName(name string) {
	if c == nil {
		return
	}
	c.fullTypeName.add(name)
}

func (c *Blueprint) GetFullTypeNames() []string {
	if c == nil {
		return nil
	}
	return c.fullTypeName.list()
}

func (c *Blueprint) SetFullTypeNames(names []string) {
	if c == nil {
		return
	}
	c.fullTypeName.set(names)
}

// Declaration returns the class that owns members and overloads. A value-local
// full-name view preserves this identity without sharing its inferred names.
func (c *Blueprint) Declaration() *Blueprint {
	if c != nil && c.declaration != nil {
		return c.declaration
	}
	return c
}

// WithValueTypeNames makes a type view for one expression. Members, methods and
// lazy declarations retain their original owners; only full names and the type
// ID are private. Construct explicitly instead of copying locks/atomic fields.
func (c *Blueprint) WithValueTypeNames(names []string) *Blueprint {
	if c == nil {
		return nil
	}
	view := &Blueprint{
		id: -1, Name: c.Name, Kind: c.Kind,
		NormalMethod: c.NormalMethod, StaticMethod: c.StaticMethod, MagicMethod: c.MagicMethod,
		NormalMember: c.NormalMember, StaticMember: c.StaticMember, ConstValue: c.ConstValue,
		CallBack: c.CallBack, Constructor: c.Constructor, Destructor: c.Destructor,
		_container: c._container, Range: c.Range,
		ParentBlueprints: c.ParentBlueprints, InterfaceBlueprints: c.InterfaceBlueprints,
		LazyBuilder: c.LazyBuilder, declaration: c.Declaration(),
	}
	view.SetFullTypeNames(names)
	return view
}

func (c *Blueprint) addFullTypeNames(names []string) {
	if c == nil {
		return
	}
	c.fullTypeName.addList(names)
}
