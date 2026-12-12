package subscription

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"

	"hms/internal/subscription/subdb"
)

// renderPDF lays out an A4 tax invoice. Core fonts only: they hold Latin text, so the rupee is written "Rs.".
func renderPDF(inv subdb.PlatformInvoice, lines []subdb.PlatformInvoiceLine) ([]byte, error) {
	var seller, buyer Party
	if err := json.Unmarshal(inv.Seller, &seller); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(inv.Buyer, &buyer); err != nil {
		return nil, err
	}
	p := fpdf.New("P", "mm", "A4", "")
	p.SetCreationDate(inv.IssuedAt)
	p.SetModificationDate(inv.IssuedAt)
	p.SetTitle("Tax invoice "+inv.Number, true)
	p.SetAuthor(seller.Name, true)
	p.SetMargins(15, 15, 15)
	p.SetAutoPageBreak(true, 15)
	p.AddPage()
	tr := p.UnicodeTranslatorFromDescriptor("")
	text := func(style string, size float64, w, h float64, s, align string) {
		p.SetFont("Helvetica", style, size)
		p.CellFormat(w, h, tr(s), "", 0, align, false, 0, "")
	}
	const width = 180.0

	// Seller on the left, the invoice's own details on the right.
	top := p.GetY()
	p.SetFont("Helvetica", "B", 13)
	p.MultiCell(110, 6, tr(seller.Name), "", "L", false)
	p.SetFont("Helvetica", "", 9)
	p.MultiCell(110, 4.5, tr(seller.Address), "", "L", false)
	p.MultiCell(110, 4.5, tr(fmt.Sprintf("GSTIN %s · State %s (%s)", seller.GSTIN, seller.State, seller.StateCode)), "", "L", false)
	if seller.Email != "" {
		p.MultiCell(110, 4.5, tr(seller.Email), "", "L", false)
	}
	left := p.GetY()
	p.SetXY(125, top)
	text("B", 15, 70, 7, "TAX INVOICE", "R")
	for _, kv := range [][2]string{{"Invoice no.", inv.Number}, {"Date", date(inv.IssuedAt)}, {"Due on", date(inv.DueAt)},
		{"Place of supply", inv.PlaceOfSupply}, {"Reverse charge", "No"}} {
		p.SetXY(125, p.GetY()+6)
		text("", 9, 30, 5, kv[0], "L")
		text("B", 9, 40, 5, kv[1], "R")
	}
	p.SetY(max(left, p.GetY()+6) + 6)

	p.SetFont("Helvetica", "B", 9)
	p.CellFormat(width, 5, tr("BILL TO"), "", 1, "L", false, 0, "")
	p.SetFont("Helvetica", "B", 11)
	p.MultiCell(width, 5.5, tr(buyer.Name), "", "L", false)
	p.SetFont("Helvetica", "", 9)
	where := strings.Join(nonEmpty(buyer.Address, buyer.City, buyer.State+" ("+buyer.StateCode+")"), ", ")
	p.MultiCell(width, 4.5, tr(where), "", "L", false)
	gstin := buyer.GSTIN
	if gstin == "" {
		gstin = "Unregistered"
	}
	p.MultiCell(width, 4.5, tr("GSTIN "+gstin), "", "L", false)
	p.Ln(6)

	cols := []struct {
		name  string
		w     float64
		align string
	}{{"#", 8, "C"}, {"Description", 92, "L"}, {"SAC", 20, "C"}, {"Qty", 12, "C"}, {"Rate", 24, "R"}, {"Amount", 24, "R"}}
	p.SetFillColor(240, 244, 248)
	p.SetFont("Helvetica", "B", 9)
	for _, c := range cols {
		p.CellFormat(c.w, 7, tr(c.name), "TB", 0, c.align, true, 0, "")
	}
	p.Ln(-1)
	p.SetFont("Helvetica", "", 9)
	for _, l := range lines {
		y := p.GetY()
		p.SetX(15 + cols[0].w)
		p.MultiCell(cols[1].w, 5, tr(l.Description), "", "L", false)
		h := p.GetY() - y
		p.SetXY(15, y)
		for i, v := range []string{fmt.Sprint(l.Line), "", l.Sac, fmt.Sprint(l.Quantity), rupees(l.UnitPaise), rupees(l.AmountPaise)} {
			if i == 1 {
				p.SetX(p.GetX() + cols[1].w)
				continue
			}
			p.CellFormat(cols[i].w, h, tr(v), "", 0, cols[i].align, false, 0, "")
		}
		p.SetY(y + h)
		p.Line(15, p.GetY(), 15+width, p.GetY())
	}
	p.Ln(3)

	sums := [][2]string{{"Taxable value", rupees(inv.TaxablePaise)}}
	if inv.IgstPaise > 0 {
		sums = append(sums, [2]string{"IGST 18%", rupees(inv.IgstPaise)})
	} else {
		sums = append(sums, [2]string{"CGST 9%", rupees(inv.CgstPaise)}, [2]string{"SGST 9%", rupees(inv.SgstPaise)})
	}
	sums = append(sums, [2]string{"Round off", rupees(inv.RoundOffPaise)})
	for _, kv := range sums {
		p.SetX(115)
		text("", 9, 50, 5.5, kv[0], "L")
		text("", 9, 30, 5.5, kv[1], "R")
		p.Ln(5.5)
	}
	p.SetX(115)
	p.SetFont("Helvetica", "B", 11)
	p.CellFormat(50, 8, tr("Total"), "T", 0, "L", false, 0, "")
	p.CellFormat(30, 8, tr(rupees(inv.TotalPaise)), "T", 1, "R", false, 0, "")
	p.Ln(4)
	p.SetFont("Helvetica", "", 9)
	p.MultiCell(width, 5, tr("Amount in words: "+inWords(inv.TotalPaise)), "", "L", false)
	p.Ln(8)
	p.SetFont("Helvetica", "", 8)
	p.SetTextColor(100, 116, 139)
	p.MultiCell(width, 4, tr("This is a computer-generated invoice and needs no signature."), "", "L", false)

	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func nonEmpty(parts ...string) (out []string) {
	for _, s := range parts {
		if strings.TrimSpace(s) != "" && s != " ()" {
			out = append(out, s)
		}
	}
	return out
}
