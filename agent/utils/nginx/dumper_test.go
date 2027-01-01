package nginx

import (
	"strings"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser"
)

func TestDumpLuaBlocks(t *testing.T) {
	blocks := map[string]string{
		"parameter": `set_by_lua_block $backend {
    return "127.0.0.1:3000"
}`,
		"table": `set_by_lua_block $backend {
    local m = { a = "x" }
    return m["a"]
}`,
		"length operator": `content_by_lua_block {
    local t = {}
    t[#t + 1] = {
        name = "a",
    }
    ngx.say(#t)
}`,
		"brace in string": `content_by_lua_block {
    ngx.say('{"a": "\"}"', '}', "\\")
}`,
		"brace in comment": `content_by_lua_block {
    -- it's a comment }
    --[[ } ]] ngx.say("x") --
    --[==[ }
    ]] } ]==]
    ngx.say("y")
}`,
		"brace in long string": `content_by_lua_block {
    local a = [[ } ]]
    local b = [=[ ]] } ]=]
    ngx.say(a, b)
}`,
	}
	for name, block := range blocks {
		t.Run(name, func(t *testing.T) {
			config, err := parser.NewStringParser("listen 80;\n" + block + "\nroot /www;\n").Parse()
			if err != nil {
				t.Fatal(err)
			}
			got := DumpConfig(config, IndentedStyle)
			if !strings.Contains(got, block) {
				t.Errorf("lua block changed, want:\n%s\ngot:\n%s", block, got)
			}
			if !strings.Contains(got, "root /www;") {
				t.Errorf("directive after the lua block is lost:\n%s", got)
			}
		})
	}
}
