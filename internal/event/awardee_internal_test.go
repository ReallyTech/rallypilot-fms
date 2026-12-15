package event

import "testing"

func TestAwardeeTextSaysEachTeamOnce(t *testing.T) {
	cases := []struct {
		team Team
		want string
	}{
		{Team{Number: 1003, Nickname: "Team 1003"}, "Team 1003"},
		{Team{Number: 1003, Nickname: "Robo Lions"}, "Team 1003, Robo Lions"},
		{Team{Number: 1003}, "Team 1003"},
	}
	for _, c := range cases {
		if got := awardeeText(Award{}, &c.team); got != c.want {
			t.Errorf("awardeeText(%+v) = %q, want %q", c.team, got, c.want)
		}
	}
}
