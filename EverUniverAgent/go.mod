module github.com/EverUniver/Agent

go 1.24.0

toolchain go1.24.7

require github.com/ever-guild/time_for_meet_bot v0.0.0

// Until time_for_meet_bot has its own tagged release the module is taken from the sibling folder
replace github.com/ever-guild/time_for_meet_bot => ../time_for_meet_bot
