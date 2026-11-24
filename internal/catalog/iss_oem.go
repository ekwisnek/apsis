package catalog

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const issOEMKind = "iss-oem"
const issOEMSource = "nasa-jsc-iss-oem"
const issOEMPage = "https://www.nasa.gov/spot-the-station/"
const issOEMURL = "https://nasa-public-data.s3.amazonaws.com/iss-coords/current/ISS_OEM/ISS.OEM_J2K_EPH.xml"

type issOEMDocument struct {
	Version  string `xml:"version,attr"`
	Created  string `xml:"header>CREATION_DATE"`
	Segments []struct {
		Metadata struct {
			ObjectID    string `xml:"OBJECT_ID"`
			Center      string `xml:"CENTER_NAME"`
			Frame       string `xml:"REF_FRAME"`
			TimeSystem  string `xml:"TIME_SYSTEM"`
			Start       string `xml:"START_TIME"`
			Stop        string `xml:"STOP_TIME"`
			UsableStart string `xml:"USEABLE_START_TIME"`
			UsableStop  string `xml:"USEABLE_STOP_TIME"`
		} `xml:"metadata"`
		Vectors []issOEMVector `xml:"data>stateVector"`
	} `xml:"body>segment"`
}

type issOEMQuantity struct {
	Units string `xml:"units,attr"`
	Value string `xml:",chardata"`
}

type issOEMVector struct {
	Epoch string         `xml:"EPOCH"`
	X     issOEMQuantity `xml:"X"`
	Y     issOEMQuantity `xml:"Y"`
	Z     issOEMQuantity `xml:"Z"`
	VX    issOEMQuantity `xml:"X_DOT"`
	VY    issOEMQuantity `xml:"Y_DOT"`
	VZ    issOEMQuantity `xml:"Z_DOT"`
}

func issOEMTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if t, err := time.Parse("2006-002T15:04:05Z07:00", value); err == nil {
		return t.UTC(), nil
	}
	t, err := parseAnalysisTime(value)
	return t.UTC(), err
}

func issOEMComponents(values [3]issOEMQuantity, units string) ([3]float64, error) {
	var result [3]float64
	for index, field := range values {
		value, err := strconv.ParseFloat(strings.TrimSpace(field.Value), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || field.Units != "" && field.Units != units {
			return result, fmt.Errorf("invalid ISS OEM %s component", units)
		}
		result[index] = value
	}
	return result, nil
}

func readISSOEM(r io.Reader, emit func(map[string]any) error) error {
	const maxBytes = 16 << 20
	limited := &io.LimitedReader{R: r, N: maxBytes + 1}
	var file struct {
		XMLName   xml.Name         `xml:"ndm"`
		Documents []issOEMDocument `xml:"oem"`
	}
	decoder := xml.NewDecoder(limited)
	if err := decoder.Decode(&file); err != nil || len(file.Documents) != 1 {
		return fmt.Errorf("expected one NASA ISS OEM in CCSDS NDM XML: %v", err)
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		switch value := token.(type) {
		case xml.Comment:
			continue
		case xml.CharData:
			if strings.TrimSpace(string(value)) == "" {
				continue
			}
		}
		return fmt.Errorf("unexpected data after NASA ISS OEM")
	}
	if limited.N == 0 {
		return fmt.Errorf("NASA ISS OEM exceeds %d bytes", maxBytes)
	}
	document := file.Documents[0]
	created, err := issOEMTime(document.Created)
	if document.Version != "2.0" || err != nil || len(document.Segments) == 0 {
		return fmt.Errorf("unsupported NASA ISS OEM version or missing issue time or segments")
	}
	var last time.Time
	count := 0
	for _, segment := range document.Segments {
		meta := segment.Metadata
		if strings.ReplaceAll(strings.TrimSpace(meta.ObjectID), "-", "") != "1998067A" ||
			meta.Center != "EARTH" || meta.Frame != "EME2000" || meta.TimeSystem != "UTC" {
			return fmt.Errorf("expected ISS (1998-067A), EARTH, EME2000, UTC OEM metadata")
		}
		start, startErr := issOEMTime(meta.Start)
		stop, stopErr := issOEMTime(meta.Stop)
		if startErr != nil || stopErr != nil || !stop.After(start) {
			return fmt.Errorf("invalid ISS OEM coverage")
		}
		usableStart, usableStop := start, stop
		if meta.UsableStart != "" {
			usableStart, err = issOEMTime(meta.UsableStart)
			if err != nil || usableStart.Before(start) {
				return fmt.Errorf("invalid ISS OEM usable start")
			}
		}
		if meta.UsableStop != "" {
			usableStop, err = issOEMTime(meta.UsableStop)
			if err != nil || usableStop.After(stop) {
				return fmt.Errorf("invalid ISS OEM usable stop")
			}
		}
		if !usableStop.After(usableStart) {
			return fmt.Errorf("invalid ISS OEM usable interval")
		}
		var previous time.Time
		for _, vector := range segment.Vectors {
			epoch, err := issOEMTime(vector.Epoch)
			if err != nil || epoch.Before(start) || epoch.After(stop) || !epoch.After(previous) {
				return fmt.Errorf("invalid or unordered ISS OEM sample epoch")
			}
			previous = epoch
			position, err := issOEMComponents([3]issOEMQuantity{vector.X, vector.Y, vector.Z}, "km")
			if err != nil {
				return err
			}
			velocity, err := issOEMComponents([3]issOEMQuantity{vector.VX, vector.VY, vector.VZ}, "km/s")
			if err != nil {
				return err
			}
			if epoch.Before(usableStart) || epoch.After(usableStop) {
				continue
			}
			if !epoch.After(last) {
				return fmt.Errorf("ISS OEM usable segments overlap or are unordered")
			}
			last = epoch
			count++
			if count > 20000 {
				return fmt.Errorf("NASA ISS OEM exceeds 20000 usable samples")
			}
			if err := emit(map[string]any{"epoch": epoch, "position_km": position, "velocity_km_s": velocity, "issued_at": created}); err != nil {
				return err
			}
		}
	}
	if count < 2 {
		return fmt.Errorf("NASA ISS OEM needs at least two usable samples")
	}
	return nil
}
