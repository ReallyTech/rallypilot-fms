package frc2026

import "github.com/penguin04172/rallypilot-fms/internal/season"

// rules are the 2026 REBUILT game rules that carry a penalty, by number and
// severity from the game manual, each with a short summary for the referees.
// Rules the manual makes minor or major by circumstance are listed as either.
var rules = []season.Rule{
	{Number: ruleG206, Severity: season.RuleMinor, Summary: "串通故意犯規以影響 RP（取消額外 RP）"},
	{Number: "G210", Severity: season.RuleMajor, Summary: "刻意迫使對方犯規的策略"},
	{Number: "G301", Severity: season.RuleMajor, Summary: "嚴重拖延比賽開始"},
	{Number: "G401", Severity: season.RuleMinor, Summary: "自動階段操作手離開站位或越過起始線"},
	{Number: "G402", Severity: season.RuleMinor, Summary: "自動階段操作手接觸機器人或操作台"},
	{Number: "G403", Severity: season.RuleMajor, Summary: "自動階段越過中線碰撞對方機器人"},
	{Number: "G404", Severity: season.RuleMajor, Summary: "機器人用得分物件降低場地挑戰難度"},
	{Number: "G405", Severity: season.RuleEither, Summary: "故意把得分物件弄出場外"},
	{Number: "G406", Severity: season.RuleMajor, Summary: "損壞得分物件"},
	{Number: "G407", Severity: season.RuleMajor, Summary: "不在己方聯盟區就射進 HUB"},
	{Number: "G408", Severity: season.RuleEither, Summary: "不當處理 HUB 剛釋出的 FUEL"},
	{Number: "G410", Severity: season.RuleMinor, Summary: "機構讓保險桿被抬離保險桿區"},
	{Number: "G412", Severity: season.RuleMajor, Summary: "抓取、勾住或纏住場地元件"},
	{Number: "G413", Severity: season.RuleMajor, Summary: "超出伸展限制"},
	{Number: "G415", Severity: season.RuleMajor, Summary: "在聯盟區外撞擊使對方損壞或失能"},
	{Number: "G416", Severity: season.RuleMajor, Summary: "故意或魯莽損壞對方機器人"},
	{Number: "G417", Severity: season.RuleMajor, Summary: "故意勾住、翻倒或纏住對方機器人"},
	{Number: "G418", Severity: season.RuleEither, Summary: "壓制對方機器人超過 3 秒"},
	{Number: "G419", Severity: season.RuleMajor, Summary: "兩台以上合作封鎖主要比賽區域"},
	{Number: "G420", Severity: season.RuleMajor, Summary: "最後 30 秒碰撞接觸塔的對方機器人"},
	{Number: "G421", Severity: season.RuleMinor, Summary: "操作手離開指定區域"},
	{Number: "G422", Severity: season.RuleMajor, Summary: "由非本隊操作手操作機器人"},
	{Number: "G423", Severity: season.RuleMinor, Summary: "操作手越線伸入 CHUTE 或 CORRAL"},
	{Number: "G424", Severity: season.RuleMajor, Summary: "操作手用得分物件降低場地挑戰難度"},
	{Number: "G425", Severity: season.RuleMajor, Summary: "用不允許的方式把 FUEL 放進場地"},
	{Number: "G426", Severity: season.RuleMinor, Summary: "教練觸碰得分物件"},
	{Number: "G427", Severity: season.RuleEither, Summary: "場外 FUEL 存放不當或沒有立即投入"},
}

// Rules lists the rules a referee picks a foul's rule from.
func (Game) Rules() []season.Rule {
	return rules
}
