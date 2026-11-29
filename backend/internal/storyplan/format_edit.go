package storyplan

// verbatimEditRules holds an edit of a verbatim plan to what that format
// allows. The lines can be reworded, but not moved, split or merged: in a
// dialogue or a chat that would change who says what, and a post reads in the
// order it was written. Scenes have no picture of their own; the background is
// changed with ApplyBackground.
func verbatimEditRules(plan Plan, ops []SceneOp, edits []SceneEdit) error {
	if len(ops) > 0 {
		return invalidEdit("the lines of a %s cannot be moved, split or merged; edit the text and make a new plan instead", verbatimNoun(plan.Format))
	}
	for i, e := range edits {
		if e.Media != nil || e.ClearMedia {
			return invalidEdit("line %d: this format has one background for the whole video, so a line cannot have its own picture", i+1)
		}
	}
	return nil
}

// ApplyBackground sets or clears the background of a verbatim plan. With
// neither a reference nor clear it returns the plan unchanged.
func ApplyBackground(plan Plan, ref *MediaRef, clear bool) (Plan, error) {
	switch {
	case ref == nil && !clear:
		return plan, nil
	case !Verbatim(plan.Format):
		return Plan{}, invalidEdit("a story has a picture for each scene, not one background")
	case ref != nil && clear:
		return Plan{}, invalidEdit("choose a background or clear it, not both")
	case clear:
		plan.Background = nil
		return plan, nil
	case !ref.Valid():
		return Plan{}, invalidEdit("that background choice is not valid")
	}
	m := *ref
	plan.Background = &m
	return plan, nil
}

func verbatimNoun(format string) string {
	if format == FormatReddit {
		return "post"
	}
	return formatNoun(format)
}
