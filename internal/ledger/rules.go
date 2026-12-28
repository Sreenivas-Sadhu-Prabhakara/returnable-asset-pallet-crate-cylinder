package ledger

// Rule is a piece of law or guidance this tool prints. Every rule the tool
// shows lives here and nowhere else, with where it was read and when.
type Rule struct {
	ID       string `json:"id"`
	Market   string `json:"market"`
	Name     string `json:"name"`
	Text     string `json:"text"`
	Meaning  string `json:"meaning"`
	Source   string `json:"source"`
	Checked  string `json:"checked"`
	Verified bool   `json:"verified"`
}

// Rules is the whole list. It is deliberately short: the tool calculates no
// tax, prints no GST rate and names no circular it could not read.
func Rules() []Rule {
	return []Rule{
		{
			ID:     "cgst-2-31-deposit",
			Market: "IN",
			Name:   "CGST Act 2017, section 2(31), first proviso (definition of \"consideration\")",
			Text: "Provided that a deposit given in respect of the supply of goods or services or both shall not be considered as payment made " +
				"for such supply unless the supplier applies such deposit as consideration for the said supply.",
			Meaning: "A refundable deposit on a crate, pallet, cylinder or keg is not, by itself, payment for a supply. When you keep it against " +
				"an asset that did not come back (a \"lost\" entry that forfeits deposit), you have applied it as consideration, and GST may be due on " +
				"that amount. This tool marks every forfeiture so you can take it to your accountant; it does not work out the tax, the rate or the " +
				"time of supply.",
			Source:   "https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/acts/2017_CGST_act/active/chapter1/section2_v1.00.html",
			Checked:  "2026-12-29",
			Verified: true,
		},
		{
			ID:     "ph-none",
			Market: "PH",
			Name:   "Philippines: no rule is carried",
			Text:   "This tool carries no Philippine tax rule on container deposits.",
			Meaning: "Ask your accountant how VAT or percentage tax applies to a deposit you forfeit. The ledger still marks every forfeiture " +
				"so the figure is ready for them.",
			Checked:  "2026-12-29",
			Verified: false,
		},
	}
}
