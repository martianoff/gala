// The lowering #996 reported, against the scoped one, on its witness program:
//
//	func area(s Shape, r int) int = s match {
//	    case Circle(r) if r > 100 => r      // matches, but the guard fails
//	    case Circle(side) => side + r        // r is the parameter
//	}
//	area(Circle(3), 7)
//
// This is not transformer output: both functions are hand-written, simplified sketches
// of a lowered `match` (the subject in a temporary, a block per arm, the guard into a
// flag, a struct field read in place of the generated Unapply). They differ only in
// where the binders are bound. areaLeaky is the shape #996's bug produced: an arm's binders are bound before
// its `if`, so the first arm's `r` (3) is still in scope in the second arm and hides
// the parameter (7), and it prints 6. areaScoped binds them only inside the branches
// that read them, as the transformer has done since the fix, and prints 10, which is what
// GALA means (galaspec: Gala.M5.w996_spec_10; the lowering the gala CLI writes:
// Gala.M5.w996_lowerFun and w996_gocore_10).
package main

import "fmt"

type Circle struct{ R int }

func areaLeaky(s Circle, r int) int {
	return func() int {
		_subj := s
		{
			_tmp_1 := _subj.R
			r := _tmp_1
			_tmp_2 := false
			if true {
				_tmp_2 = r > 100
			}
			if _tmp_2 {
				return r
			} else {
				_tmp_3 := _subj.R
				side := _tmp_3
				if true {
					return side + r
				} else {
					panic("no match arm matched")
				}
			}
		}
	}()
}

func areaScoped(s Circle, r int) int {
	return func() int {
		_subj := s
		{
			_tmp_1 := _subj.R
			_tmp_2 := false
			if true {
				r := _tmp_1
				_tmp_2 = r > 100
			}
			if _tmp_2 {
				r := _tmp_1
				return r
			} else {
				_tmp_3 := _subj.R
				if true {
					side := _tmp_3
					return side + r
				} else {
					panic("no match arm matched")
				}
			}
		}
	}()
}

func main() {
	fmt.Println(areaLeaky(Circle{3}, 7))
	fmt.Println(areaScoped(Circle{3}, 7))
}
