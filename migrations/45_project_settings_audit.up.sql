CREATE TRIGGER audit_project_chaos AFTER INSERT OR UPDATE OR DELETE ON project_chaos
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Chaos','settings');

CREATE TRIGGER audit_project_delay AFTER INSERT OR UPDATE OR DELETE ON project_response_delays
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Response delay','distribution');

CREATE TRIGGER audit_journal_settings AFTER INSERT OR UPDATE OR DELETE ON project_journal_capture
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Request journal',
    'record_bodies','header_names','query_names','cookie_names','record_url','record_origin','include_binary_bodies');

CREATE TRIGGER audit_proxy_recording AFTER INSERT OR UPDATE OR DELETE ON project_proxy_recording
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('setting','Proxy recording','target');

-- Request admission updates tokens and sampled_at on every successful use.
CREATE TRIGGER audit_rate_limit AFTER INSERT OR DELETE OR UPDATE OF project_id,name,rate,unit,burst,is_default ON rest_rate_limits
FOR EACH ROW EXECUTE FUNCTION record_project_resource_change('rate_limit','','name','rate','unit','burst','is_default');
