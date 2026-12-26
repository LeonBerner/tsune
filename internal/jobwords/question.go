package jobwords

import tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"

type QuestionKind int

const (
	// Look is for a job that waits for a person in a way that has no answer in a client.
	Look QuestionKind = iota
	Approve
	Merge
	AllowPush
	OverBudget
	Failed
)

// Word asks the question in one or two words.
func (k QuestionKind) Word() string { return "" }

// Question is what a job asks a person now. Two of one job are equal only if the job asks nothing new.
type Question struct {
	Kind QuestionKind
	// Value tells two questions of the same kind apart.
	Value string
}

// QuestionOf is for a job of the inbox.
func QuestionOf(*tsunev1.Job) Question { return Question{} }
