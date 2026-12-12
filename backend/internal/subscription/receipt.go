package subscription

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"strings"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"
	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/files"
	"hms/internal/httpx"
	"hms/internal/subscription/subdb"
)

var errNoReceipt = &httpx.Error{Status: 404, Code: "no_receipt", Message: "This payment has no receipt: it hasn't been verified."}

func qrImage(text string) (string, error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return "", err
	}
	if code, err = barcode.Scale(code, 360, 360); err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, code); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

func methodName(m string) string {
	switch m {
	case "bank":
		return "Bank transfer"
	case "cheque":
		return "Cheque"
	case "credit":
		return "Credit from an earlier payment"
	}
	return strings.ToUpper(m)
}

// renderReceipt is an A4 payment receipt against a tax invoice. It is not a tax invoice itself.
func renderReceipt(p subdb.PaymentSubmission, inv subdb.PlatformInvoice, account string) ([]byte, error) {
	var seller, buyer Party
	if err := json.Unmarshal(inv.Seller, &seller); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(inv.Buyer, &buyer); err != nil {
		return nil, err
	}
	at := *p.DecidedAt
	d := fpdf.New("P", "mm", "A4", "")
	d.SetCreationDate(at)
	d.SetModificationDate(at)
	d.SetTitle("Payment receipt "+*p.ReceiptNumber, true)
	d.SetAuthor(seller.Name, true)
	d.SetMargins(15, 15, 15)
	d.AddPage()
	tr := d.UnicodeTranslatorFromDescriptor("")
	const width = 180.0

	top := d.GetY()
	d.SetFont("Helvetica", "B", 13)
	d.MultiCell(110, 6, tr(seller.Name), "", "L", false)
	d.SetFont("Helvetica", "", 9)
	d.MultiCell(110, 4.5, tr(seller.Address), "", "L", false)
	d.MultiCell(110, 4.5, tr("GSTIN "+seller.GSTIN), "", "L", false)
	left := d.GetY()
	d.SetXY(125, top)
	d.SetFont("Helvetica", "B", 15)
	d.CellFormat(70, 7, tr("PAYMENT RECEIPT"), "", 0, "R", false, 0, "")
	for _, kv := range [][2]string{{"Receipt no.", *p.ReceiptNumber}, {"Date", date(at)}, {"Payment", payNumber(p.Number)}} {
		d.SetXY(125, d.GetY()+6)
		d.SetFont("Helvetica", "", 9)
		d.CellFormat(30, 5, tr(kv[0]), "", 0, "L", false, 0, "")
		d.SetFont("Helvetica", "B", 9)
		d.CellFormat(40, 5, tr(kv[1]), "", 0, "R", false, 0, "")
	}
	d.SetY(max(left, d.GetY()+6) + 6)

	d.SetFont("Helvetica", "B", 9)
	d.CellFormat(width, 5, tr("RECEIVED FROM"), "", 1, "L", false, 0, "")
	d.SetFont("Helvetica", "B", 11)
	d.MultiCell(width, 5.5, tr(buyer.Name), "", "L", false)
	d.SetFont("Helvetica", "", 9)
	if buyer.GSTIN != "" {
		d.MultiCell(width, 4.5, tr("GSTIN "+buyer.GSTIN), "", "L", false)
	}
	d.Ln(6)

	rows := [][2]string{{"Against invoice", inv.Number + " (" + rupees(inv.TotalPaise) + ")"}, {"Method", methodName(p.Method)}}
	if p.Utr != nil {
		rows = append(rows, [2]string{"UTR / reference", *p.Utr})
	}
	if account != "" {
		rows = append(rows, [2]string{"Paid into", account})
	}
	if p.CreditedOn != nil {
		rows = append(rows, [2]string{"Credited on", date(*p.CreditedOn)})
	}
	rows = append(rows, [2]string{"Verified by", strings.Join(nonEmpty(derefName(p.VerifiedName), derefName(p.ApprovedName)), ", approved by ")})
	for _, kv := range rows {
		d.SetFont("Helvetica", "", 9)
		d.CellFormat(50, 6, tr(kv[0]), "B", 0, "L", false, 0, "")
		d.SetFont("Helvetica", "B", 9)
		d.CellFormat(width-50, 6, tr(kv[1]), "B", 1, "L", false, 0, "")
	}
	d.Ln(4)
	d.SetFont("Helvetica", "B", 12)
	d.CellFormat(width, 8, tr("Amount received: "+rupees(*p.ReceivedPaise)), "", 1, "L", false, 0, "")
	d.SetFont("Helvetica", "", 9)
	d.MultiCell(width, 5, tr("In words: "+inWords(*p.ReceivedPaise)), "", "L", false)
	if p.Status == "partial" {
		d.MultiCell(width, 5, tr("Part payment: the invoice was not yet fully paid with this payment."), "", "L", false)
	}
	d.Ln(8)
	d.SetFont("Helvetica", "", 8)
	d.SetTextColor(100, 116, 139)
	d.MultiCell(width, 4, tr("This receipt is computer-generated and needs no signature. GST is charged on the invoice, not on this receipt."), "", "L", false)

	var out bytes.Buffer
	if err := d.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// receiptLink stores the receipt the first time it is asked for. A decided payment never changes, so neither does it.
func (s *Service) receiptLink(ctx context.Context, tenantID, id uuid.UUID) (string, error) {
	var p subdb.PaymentSubmission
	var inv subdb.PlatformInvoice
	account := ""
	err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		p, err = q.Submission(ctx, subdb.SubmissionParams{TenantID: tenantID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPayment
		}
		if err != nil {
			return err
		}
		if p.ReceiptNumber == nil {
			return errNoReceipt
		}
		if p.PdfKey != nil {
			return nil
		}
		if p.AccountID != nil {
			acc, err := q.Account(ctx, *p.AccountID)
			if err != nil {
				return err
			}
			account = acc.Masked
		}
		inv, err = q.Invoice(ctx, subdb.InvoiceParams{TenantID: tenantID, ID: p.InvoiceID})
		return err
	})
	if err != nil {
		return "", err
	}
	if p.PdfKey != nil {
		return s.Files.Link(ctx, *p.PdfKey)
	}
	data, err := renderReceipt(p, inv, account)
	if err != nil {
		return "", fmt.Errorf("receipt pdf: %w", err)
	}
	f, err := s.Files.Put(ctx, tenantID, "receipts", "application/pdf", "pdf", data)
	if err != nil {
		return "", err
	}
	key := f.Key
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		n, err := q.SetReceiptPDF(ctx, subdb.SetReceiptPDFParams{TenantID: tenantID, ID: id, PdfKey: &f.Key})
		if err != nil {
			return err
		}
		if n == 0 {
			again, err := q.Submission(ctx, subdb.SubmissionParams{TenantID: tenantID, ID: id})
			if err == nil && again.PdfKey != nil {
				key = *again.PdfKey
			}
			return err
		}
		return files.Record(ctx, tx, tenantID, f, uuid.Nil)
	})
	if err != nil || key != f.Key {
		s.Files.Remove(ctx, f.Key)
	}
	if err != nil {
		return "", err
	}
	return s.Files.Link(ctx, key)
}
