//go:build android || ios || mobile || ci

package ui

import "fyne.io/fyne/v2"

func (s *swiper) Dragged(e *fyne.DragEvent) { s.drag(e.Dragged) }
func (s *swiper) DragEnd()                  { s.dragEnd() }
