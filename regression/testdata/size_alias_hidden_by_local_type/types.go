package main

type Inner []int

func (i Inner) Size() int { return 42 }

func NewInner() Inner { return Inner{1, 2, 3} }
