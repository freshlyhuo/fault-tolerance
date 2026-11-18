package microrepair

import "sort"

type Command struct {
	Name       string `json:"name"`
	Service    string `json:"service,omitempty"`
	Path       string `json:"path,omitempty"`
	HardwareID int    `json:"hardware_id,omitempty"`
	Value      int    `json:"value"`
	Supported  bool   `json:"supported"`
	Reason     string `json:"reason,omitempty"`
}

// Only the 16 complete mappings in 修复镜像跨容器接口调用说明.md are executable.
func commandCatalog() map[string]Command {
	commands := map[string]Command{}
	add := func(name, service, path string, hardwareID, value int) {
		commands[name] = Command{Name: name, Service: service, Path: path, HardwareID: hardwareID, Value: value, Supported: true}
	}
	for _, p := range []struct {
		name      string
		id, value int
	}{
		{"K50003", 26, 1}, {"K50004", 26, 0}, {"K52002", 19, 0},
		{"K52130", 20, 1}, {"K50001", 19, 1}, {"K51001", 21, 1},
		{"K51002", 21, 0}, {"K51003", 22, 1}, {"K51004", 22, 0},
		{"K51005", 18, 1}, {"K51006", 18, 0}, {"K51007", 23, 1}, {"K51008", 23, 0},
	} {
		add(p.name, "POWER", "/power/set", p.id, p.value)
	}
	add("K50011", "THERMAL", "/temp/set", 30, 1)
	add("K50132", "THERMAL", "/temp/set", 28, 1)
	add("K50005", "THERMAL", "/temp/set", 31, 1)
	for name, reason := range map[string]string{
		"K50032":  "partial mapping: closing discharge switch does not implement prohibition on reopening",
		"K50164":  "partial mapping: GNSSB power-on does not implement a complete A/B switchover",
		"K53029":  "flywheel test device, mode, speed and torque parameters are unconfirmed",
		"K52519":  "communication route and cmd/len parameters are unconfirmed",
		"K55501":  "communication cmd/len parameters are unconfirmed",
		"K55502":  "communication cmd/len parameters are unconfirmed",
		"K50502":  "communication cmd/len parameters are unconfirmed",
		"K50504":  "communication cmd/len parameters are unconfirmed",
		"K50166":  "AD restart interface is not provided",
		"K50175":  "OC restart interface is not provided",
		"K50165":  "onboard computer switchover interface is not provided",
		"K500038": "CAN termination disable interface is not provided",
		"K500037": "CAN termination enable interface is not provided",
	} {
		commands[name] = Command{Name: name, Reason: reason}
	}
	return commands
}

func Commands() []Command {
	commands := commandCatalog()
	out := make([]Command, 0, len(commands))
	for _, cmd := range commands {
		out = append(out, cmd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
