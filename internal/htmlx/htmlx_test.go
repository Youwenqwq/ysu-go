package htmlx_test

import (
	"testing"

	"github.com/Youwenqwq/ysu-go/internal/htmlx"
)

func TestExtractHiddenFieldsScopedByCllt(t *testing.T) {
	html := `
	<html><body>
		<form>
			<input type="hidden" name="cllt" value="dynamicLogin" />
			<input type="hidden" name="execution" value="exec-dyn" />
		</form>
		<form>
			<input type="hidden" name="cllt" value="userNameLogin" />
			<input type="hidden" name="execution" value="exec-user" />
			<input type="hidden" id="pwdEncryptSalt" value="1234567890abcdef" />
		</form>
		<div id="showErrorTip">用户名或密码错误</div>
	</body></html>`

	fields := htmlx.ExtractHiddenFields(html, "userNameLogin")
	if fields["execution"] != "exec-user" {
		t.Fatalf("expected exec-user, got %q", fields["execution"])
	}
	if fields["pwdEncryptSalt"] != "1234567890abcdef" {
		t.Fatalf("expected salt, got %q", fields["pwdEncryptSalt"])
	}
	if msg := htmlx.ExtractErrorMessage(html); msg != "用户名或密码错误" {
		t.Fatalf("expected error message, got %q", msg)
	}
}

func TestParseTables(t *testing.T) {
	html := `<table>
		<tr><th>课程</th><th>学分</th></tr>
		<tr><td><a href="/detail/1">劳动实践</a></td><td>2.0</td></tr>
	</table>`
	tables := htmlx.ParseTables(html)
	if len(tables) != 1 {
		t.Fatalf("expected 1 table, got %d", len(tables))
	}
	if tables[0].Headers[0] != "课程" || tables[0].Rows[0][0] != "劳动实践" || tables[0].Links[0][0] != "/detail/1" {
		t.Fatalf("unexpected table parse result: %+v", tables[0])
	}
}
