//nolint:makezero
package dotnet

// Dotnet Serialization functions related to viewstate

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path"
	"strings"

	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/encryption"
	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/output"
	"github.com/yaklang/yaklang/common/gadget/dotnet/internal/transform"
)

func GenerateViewstateHMAC(data string, algo string, hexKey string) (string, bool) {
	var hmacHash []byte

	key, err := hex.DecodeString(hexKey)
	if err != nil {
		output.PrintfFrameworkError("Invalid key provided: %s", err)

		return "", false
	}

	switch algo {
	case "sha1":
		h := hmac.New(sha1.New, key)
		h.Write([]byte(data))
		hmacHash = h.Sum(nil)
	case "sha256":
		h := hmac.New(sha256.New, key)
		h.Write([]byte(data))
		hmacHash = h.Sum(nil)
	default:
		output.PrintfFrameworkError("Unsupported algorithm: %s", algo)

		return "", false
	}

	return hex.EncodeToString(hmacHash), true
}

// hex decode the generator and 'fix the endianness', a.k.a reverse the bytes since this is basically always going to be the same.
func GeneratorToArray(input string) ([]byte, bool) {
	if len(input) != 8 {
		output.PrintFrameworkError("Invalid generator length, should be 8 characters (4 hex bytes)")

		return []byte{}, false
	}
	decodedBytes, err := hex.DecodeString(input)
	if err != nil {
		output.PrintError("Could not decode string")

		return []byte{}, false
	}

	for i, j := 0, len(decodedBytes)-1; i < j; i, j = i+1, j-1 {
		decodedBytes[i], decodedBytes[j] = decodedBytes[j], decodedBytes[i]
	}

	return decodedBytes, true
}

// Takes payloadData, a machineKey, and a generator (can be empty) and returns a base64 encoded, signed payload.
// payloadData should be a dotnet serialized payload.
func CreateViewstatePayload(payloadData string, machineKey string, generator string) (string, bool) {
	// turn the hardcoded generator into an expected form to sign it
	generatorArray, ok := GeneratorToArray(generator)
	if !ok {
		return "", false
	}
	payloadAndGenerator := payloadData + string(generatorArray)

	// get the HMAC signature using hardcoded key
	hmac, ok := GenerateViewstateHMAC(payloadAndGenerator, "sha256", machineKey)
	if !ok {
		return "", false
	}

	output.PrintfFrameworkDebug("HMAC=%s,Payload=%s", hmac, payloadData)

	// convert it into bytes
	hmacDecoded, err := hex.DecodeString(hmac)
	if err != nil {
		output.PrintfFrameworkError("Could not decode returned hmac from hex hmac=%s, err=%s", hmac, err)

		return "", false
	}

	// append the signature, encode it all, ship it
	payloadDataWithHmac := payloadData + string(hmacDecoded)

	b64Bytes := make([]byte, base64.StdEncoding.EncodedLen(len(payloadDataWithHmac)))
	base64.StdEncoding.Encode(b64Bytes, []byte(payloadDataWithHmac))
	encodedPayload := string(b64Bytes)

	output.PrintFrameworkDebug(encodedPayload)

	return encodedPayload, true
}

// Formats the provided webpath to the required "specificPurpose" format. Used with SP800-108 to derive the needed keys.
func getPurpose(webPath string) string {
	dirname := path.Dir(webPath)
	dirnameCaps := strings.ToUpper(dirname)
	path := strings.TrimPrefix(webPath, "/")
	path = strings.TrimSuffix(path, "/")
	path = strings.ReplaceAll(path, ".", "_")
	pathCaps := strings.ToUpper(strings.ReplaceAll(path, "/", "_"))

	return "*TemplateSourceDirectory: " + dirnameCaps + "%" + "Type: " + pathCaps
}

// Encrypts and signs the viewstate using the provided keys and algorithms.
func EncryptViewState(plaintext []byte, encryptionKey []byte, validationKey []byte, validationAlg string, encryptionAlg string) ([]byte, bool) {
	var data []byte
	output.PrintfFrameworkDebug("Validation key: %02x | Encryption key: %02x", validationKey, encryptionKey)

	encryptionAlg = strings.ToLower(encryptionAlg)
	switch encryptionAlg {
	case "aes":
		padded, ok := encryption.PKCS7Pad(plaintext, aes.BlockSize)
		if !ok {
			return []byte{}, false
		}

		block, err := aes.NewCipher(encryptionKey)
		if err != nil {
			output.PrintfFrameworkError("Error creating cipher: %v", err)

			return []byte{}, false
		}

		// generating iv to start the buffer we'll return
		if os.Getenv("DEBUGMODE") == "1" { // for unit test purposes
			data = make([]byte, aes.BlockSize)
			// Fill the slice with 0x01
			for i := range data {
				data[i] = 0x01
			}
		} else {
			data = make([]byte, aes.BlockSize)
			if _, err := rand.Read(data); err != nil {
				return []byte{}, false
			}
		}

		ciphertext := make([]byte, len(padded))
		cipher.NewCBCEncrypter(block, data).CryptBlocks(ciphertext, padded)
		data = append(data, ciphertext...)

	default:
		output.PrintfFrameworkError("Unsupported encryption algo provided: %s, currently supported: aes", encryptionAlg)

		return []byte{}, false
	}

	// sign it
	var mac []byte
	switch validationAlg {
	case "sha1":
		output.PrintFrameworkDebug("Using validation algo: sha1")
		h := hmac.New(sha1.New, validationKey)
		h.Write(data)
		mac = h.Sum(nil)
	default: // sha256
		output.PrintFrameworkDebug("Using validation algo: sha256")
		h := hmac.New(sha256.New, validationKey)
		h.Write(data)
		mac = h.Sum(nil)
	}

	return append(data, mac...), true
}

/*
Protect implements the data protection APIs in dotnet, which can be pulled directly from web.config content, in order to encrypt content that is used in deserialization functions in modern applications. This is the function you will want to use to produce an encrypt and signed .NET serialization payload. By default the output is not URL encoded.
*/
func Protect(decryptionKeyHex string, validationKeyHex string, validationAlg string, encryptionAlg string, webPath string, payload []byte) (string, bool) {
	derivedDecryptionKey, derivedValidationKey, ok := DeriveKeys(decryptionKeyHex, validationKeyHex, webPath)
	if !ok {
		output.PrintfFrameworkError("Failed to derive")

		return "", false
	}

	encrypted, ok := EncryptViewState(payload, derivedDecryptionKey, derivedValidationKey, validationAlg, encryptionAlg)
	if !ok {
		output.PrintfFrameworkError("Failed to encrypt")

		return "", false
	}

	return transform.EncodeBase64(string(encrypted)), true
}

// Derives the "actual" encryption and signing keys based on the provided web path.
func DeriveKeys(decryptionKeyHex string, validationKeyHex string, webPath string) ([]byte, []byte, bool) {
	decryptionKey, err := hex.DecodeString(decryptionKeyHex)
	if err != nil {
		output.PrintfFrameworkError("Failed to decode provided decryption key: %s, err: %v", decryptionKeyHex, err)

		return []byte{}, []byte{}, false
	}

	validationKey, err := hex.DecodeString(validationKeyHex)
	if err != nil {
		output.PrintfFrameworkError("Failed to decode provided validation key: %s", validationKeyHex)

		return []byte{}, []byte{}, false
	}

	label := "WebForms.HiddenFieldPageStatePersister.ClientState" // this is the static "primary purpose" for asp.net stuff.
	context := getPurpose(webPath)

	derivedDecryptionKey := encryption.SP800108HMACSHA512(decryptionKey, []byte(label), []byte(context), len(decryptionKey))
	derivedValidationKey := encryption.SP800108HMACSHA512(validationKey, []byte(label), []byte(context), len(validationKey))

	return derivedDecryptionKey, derivedValidationKey, true
}
