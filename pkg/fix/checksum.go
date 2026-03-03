package fix

// ==============================================================================
// CHECKSUM CALCULATION
// ==============================================================================
//
// Every FIX message ends with a checksum (Tag 10) to detect data corruption.
//
// === HOW IT WORKS ===
// 1. Take ALL the bytes in the message BEFORE the checksum field (10=xxx|)
// 2. Add up every single byte value
// 3. Take the result modulo 256 (remainder when divided by 256)
// 4. Format as a 3-digit string with leading zeros
//
// === EXAMPLE ===
// Message: "8=FIX.4.2|9=5|35=A|" (where | is SOH = byte 0x01)
//
// Sum each byte:
//   '8' = 56, '=' = 61, 'F' = 70, 'I' = 73, 'X' = 88, '.' = 46,
//   '4' = 52, '.' = 46, '2' = 50, SOH = 1, '9' = 57, '=' = 61,
//   '5' = 53, SOH = 1, '3' = 51, '5' = 53, '=' = 61, 'A' = 65, SOH = 1
//   Total = 946
//   946 mod 256 = 178
//   Formatted = "178"
//
// The receiver recalculates this checksum and compares it with the one in the message.
// If they don't match → the message was corrupted during transmission.

import "fmt"

// CalculateChecksum computes the FIX checksum for the given bytes.
//
// It sums all byte values and returns the result mod 256, formatted as a
// 3-character zero-padded string (e.g., "005", "128", "255").
//
// Parameters:
//   - data: the raw bytes of the FIX message UP TO (but NOT including) the "10=" field
//
// Returns:
//   - A 3-character string representing the checksum (e.g., "178")
func CalculateChecksum(data []byte) string {
	// Step 1: Sum all byte values
	sum := 0
	for _, b := range data {
		sum += int(b)
	}

	// Step 2: Mod 256 to keep it within a single byte range (0-255)
	checksum := sum % 256

	// Step 3: Format with leading zeros to always be 3 digits
	// Examples: 5 → "005", 42 → "042", 178 → "178"
	return fmt.Sprintf("%03d", checksum)
}
