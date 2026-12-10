import { jsPDF } from 'jspdf'
import QRCode from 'qrcode'
import { getKioskIntlLocale } from '@/i18n'
import type { CheckinBadge, GeneratedBadgePdf } from '@/types/kiosk'

export interface BadgeSpoolResult {
  mode: 'tauri' | 'browser'
  location: string
}

function slugifyName(value: string): string {
  const cleaned = value
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 32)
  return cleaned || 'visitor'
}

function formatCheckinTimestamp(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) {
    return iso
  }
  return new Intl.DateTimeFormat(getKioskIntlLocale(), {
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(date)
}

export async function generateVisitorBadgePdf(
  badge: CheckinBadge,
  eventTitle: string,
  qrToken: string,
): Promise<GeneratedBadgePdf> {
  // A6 Portrait (105mm x 148mm) — standard exhibition lanyard badge format
  const doc = new jsPDF({
    orientation: 'portrait',
    unit: 'mm',
    format: 'a6',
  })

  const pageWidth = 105
  const pageHeight = 148

  // Clean white canvas + outer cut-line border
  doc.setFillColor(255, 255, 255)
  doc.rect(0, 0, pageWidth, pageHeight, 'F')
  doc.setDrawColor(203, 213, 225)
  doc.setLineWidth(0.4)
  doc.rect(4, 4, pageWidth - 8, pageHeight - 8)

  // Lanyard slot indicator at top center
  doc.setDrawColor(148, 163, 184)
  doc.setLineWidth(0.4)
  doc.roundedRect(pageWidth / 2 - 9, 7, 18, 3.5, 1.7, 1.7, 'S')

  // Dark utilitarian header band
  doc.setFillColor(15, 23, 42)
  doc.rect(4, 14, pageWidth - 8, 21, 'F')

  doc.setTextColor(148, 163, 184)
  doc.setFont('helvetica', 'bold')
  doc.setFontSize(7.5)
  doc.text('XHIBIA ADMISSION PASS', pageWidth / 2, 20, { align: 'center' })

  doc.setTextColor(255, 255, 255)
  doc.setFont('helvetica', 'bold')
  doc.setFontSize(11)
  const wrappedTitle = doc.splitTextToSize(eventTitle.toUpperCase(), pageWidth - 18) as string[]
  doc.text(wrappedTitle.slice(0, 2), pageWidth / 2, 26.5, { align: 'center' })

  // High-contrast badge role banner (thermal-printer friendly)
  const primaryLabel = (badge.badge_label || badge.ticket_type_name || 'VISITOR').trim().toUpperCase()
  doc.setFillColor(15, 23, 42)
  doc.rect(10, 38, pageWidth - 20, 11, 'F')

  doc.setTextColor(255, 255, 255)
  doc.setFont('helvetica', 'bold')
  const bannerFontSize = primaryLabel.length > 18 ? 10.5 : 13
  doc.setFontSize(bannerFontSize)
  doc.text(primaryLabel.slice(0, 28), pageWidth / 2, 45.2, { align: 'center' })

  // Optional Section / Zone bar clearly below badge banner
  const sectionText = badge.section?.trim()
  if (sectionText) {
    doc.setFillColor(255, 255, 255)
    doc.setDrawColor(15, 23, 42)
    doc.setLineWidth(0.55)
    doc.rect(10, 51, pageWidth - 20, 7.2, 'FD')

    doc.setTextColor(15, 23, 42)
    doc.setFont('helvetica', 'bold')
    doc.setFontSize(8.5)
    doc.text(`SECTION: ${sectionText.toUpperCase().slice(0, 30)}`, pageWidth / 2, 55.8, {
      align: 'center',
    })
  }

  // Attendee name (large bold)
  const companyText = badge.attendee_company?.trim() || ''
  const titleText = badge.attendee_title?.trim() || ''
  const hasOrgMeta = Boolean(companyText || titleText)

  const nameStartY = sectionText ? 65 : 60
  doc.setTextColor(15, 23, 42)
  doc.setFont('helvetica', 'bold')
  doc.setFontSize(hasOrgMeta ? 16 : 17)
  const wrappedName = doc.splitTextToSize(badge.attendee_name, pageWidth - 18) as string[]
  const nameLines = wrappedName.slice(0, 2)
  doc.text(nameLines, pageWidth / 2, nameStartY, { align: 'center' })

  let cursorY = nameStartY + nameLines.length * (hasOrgMeta ? 6 : 6.5) + 1

  // Optional Company / Organization & Job Title directly under attendee name
  if (companyText) {
    doc.setTextColor(30, 41, 59)
    doc.setFont('helvetica', 'bold')
    doc.setFontSize(9.5)
    doc.text(companyText.slice(0, 40), pageWidth / 2, cursorY, { align: 'center' })
    cursorY += 4.5
  }

  if (titleText) {
    doc.setTextColor(71, 85, 105)
    doc.setFont('helvetica', 'normal')
    doc.setFontSize(8.5)
    doc.text(titleText.slice(0, 42), pageWidth / 2, cursorY, { align: 'center' })
    cursorY += 4.2
  }

  // Attendee email
  doc.setTextColor(100, 116, 139)
  doc.setFont('helvetica', 'normal')
  doc.setFontSize(8)
  doc.text(badge.attendee_email, pageWidth / 2, cursorY, { align: 'center' })

  // Divider line
  const dividerY = Math.max(cursorY + 3.5, sectionText ? 82 : 77)
  doc.setDrawColor(226, 232, 240)
  doc.setLineWidth(0.35)
  doc.line(12, dividerY, pageWidth - 12, dividerY)

  // Embedded scannable QR code
  const qrDataUrl = await QRCode.toDataURL(qrToken, {
    width: 320,
    margin: 1,
    color: {
      dark: '#0f172a',
      light: '#ffffff',
    },
  })

  const availableForQr = 123 - (dividerY + 3)
  const qrSize = Math.max(26, Math.min(37, availableForQr))
  const qrX = (pageWidth - qrSize) / 2
  const qrY = dividerY + 3
  doc.addImage(qrDataUrl, 'PNG', qrX, qrY, qrSize, qrSize)

  // Footer metadata
  const footerY = 128
  doc.setDrawColor(226, 232, 240)
  doc.line(10, footerY - 3, pageWidth - 10, footerY - 3)

  doc.setTextColor(100, 116, 139)
  doc.setFont('helvetica', 'normal')
  doc.setFontSize(7.5)
  doc.text(`CHECKED IN: ${formatCheckinTimestamp(badge.checked_in_at)}`, pageWidth / 2, footerY + 2, {
    align: 'center',
  })

  doc.setFont('courier', 'normal')
  doc.setFontSize(7)
  doc.text(`TICKET ID: ${badge.ticket_id}`, pageWidth / 2, footerY + 7.5, {
    align: 'center',
  })

  const arrayBuffer = doc.output('arraybuffer')
  const bytes = new Uint8Array(arrayBuffer)
  const blob = new Blob([bytes], { type: 'application/pdf' })
  const blobUrl = URL.createObjectURL(blob)
  const shortId = badge.ticket_id.slice(0, 8)
  const filename = `badge-${slugifyName(badge.attendee_name)}-${shortId}.pdf`

  return {
    bytes,
    blobUrl,
    filename,
  }
}

export function isTauriRuntime(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

export async function spoolBadgePdf(pdf: GeneratedBadgePdf): Promise<BadgeSpoolResult> {
  if (isTauriRuntime()) {
    const { invoke } = await import('@tauri-apps/api/core')
    const savedPath = await invoke<string>('save_badge_pdf', {
      filename: pdf.filename,
      pdfBytes: Array.from(pdf.bytes),
    })
    return {
      mode: 'tauri',
      location: savedPath,
    }
  }

  const link = document.createElement('a')
  link.href = pdf.blobUrl
  link.download = pdf.filename
  document.body.appendChild(link)
  link.click()
  link.remove()

  return {
    mode: 'browser',
    location: pdf.filename,
  }
}
